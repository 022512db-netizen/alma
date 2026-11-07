# Postmortem: 桌面端主进程卡顿与嵌入模型内存占用

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-346 |
| **严重级别** | P1 - 高（主进程长时间阻塞 / 内存占用显著增加） |
| **影响范围** | 使用桌面端且数据库较大的用户；启动首屏、线程列表加载、本地嵌入 / Activity 嵌入相关功能 |
| **发生时间** | 2026-11-07 ~ 2026-11-07 |
| **持续时间** | 约 59 分钟（两个修复提交间隔 58 分 31 秒；用户受影响窗口可能更长） |
| **修复 Commits** | 2 个 |

## 事故描述

桌面端主进程在启动和运行期间出现多秒级卡顿，并伴随着嵌入模型带来的内存异常增长。综合两个修复提交来看，问题主要有以下表现：

1. **启动期全表扫描阻塞主线程**：`chat_messages` 表上的 legacy base64 图片探测和 NULL 字段回填以单条 SQL 或整表更新的方式同步执行。在 900 MB 级别的 profile 上，legacy base64 探测可耗时约 4.0 秒，NULL 字段回填约 1.7 秒，全部发生在首屏窗口加载之前或启动关键路径中。

2. **线程列表接口同步解析大字段**：`GET /api/threads` 在返回线程列表时解析了 `activePath` 和 `savedTails` 等每消息级记账数据。在 6.6k 线程的 profile 上，`metadata` 中的这些字段约占总量的 1.64 MB / 1.83 MB，导致该接口同步主进程耗时 180–520 ms。

3. **本地嵌入模型内存固定占用**：transformers/onnx 嵌入模型在主进程内运行或常驻，首次 activity embed 后主进程 RSS 从 577 MB 上升到约 1.9 GB，且不再回落。

4. **空闲模型卸载调度不精确**：空闲卸载定时器按“当前时间 + 完整窗口”重新调度，而实际上一段时间后某个模型可能已经已经空闲很久，导致模型最多可能常驻两倍空闲窗口。

5. **更新重启路径缺少用户确认**：本地 `POST /api/update/install` 可由 agent 或脚本触发，原逻辑可能在后台无用户确认的情况下重启应用。

6. **启动索引构建时机不当**：`idx_activity_snapshots_tier_time` 最初放在 `createTables` 中同步创建，冷缓存下构建约 463 ms，阻塞首屏。

该事故属于性能与资源管理类 P1 问题，用户在较大数据量下会明显感知启动缓慢、切换线程时界面卡顿、内存占用高，并可能被后台更新流程意外打断。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-07 17:54:57 +0800 | 首个修复提交：将多秒级 stall 移出主线程并停止固定约 1.3 GB 嵌入模型内存 | `7b2cd13a` |
| 2026-11-07 18:53:28 +0800 | 补全修复：全表消息扫描移入 worker；NULL 修复只执行一次；activity 索引延后至首屏后；嵌入模型空闲卸载调度精化 | `fa3c7b83` |

## 根因分析

### 核心问题：Electron 主进程关键路径上的同步 CPU / IO 密集型操作

多个模块在 Electron 主进程中直接执行同步 SQLite 全表扫描、大 JSON 解析或模型推理。主进程同时承载窗口管理、IPC、HTTP 服务和 UI 渲染调度，任何多秒级同步任务都会冻结整个桌面端。

---

### 问题 1: legacy base64 图片探测每次启动全表扫描 `chat_messages`

**文件**: `electron/database-sqlite.ts`、`electron/server.ts`

**问题**：

修复前，legacy base64 图片检测对 `chat_messages.message` 执行 `LIKE` 全表扫描。该查询没有可用索引，且 `message` 列可能包含几十 MB 的大行。提交说明量化为“每次启动 4.0 秒全扫描”。扫描在主进程同步执行，窗口在扫描完成之前无法及时恢复。

**修复**：

第一个提交先将全表扫描拆成按 `rowid` 分片的范围扫描，每个分片之间允许主进程让出事件循环；第二个提交进一步将整表扫描放入 `messageScan.worker.ts` worker 线程，只有 worker 不可用时才回退到主线程分片扫描。

```typescript
// 修复代码：按 rowid 范围扫描，单次范围可控
getMaxMessageRowid(): number {
    if (!this.sqlite) throw new Error('Database not initialized');
    const row = this.sqlite.prepare('SELECT COALESCE(MAX(rowid), 0) AS m FROM chat_messages').get() as { m: number };
    return row.m;
}

findMessageIdsWithLegacyBase64ImagesInRange(afterRowid: number, upToRowid: number): string[] {
    if (!this.sqlite) throw new Error('Database not initialized');
    const rows = this.sqlite
        .prepare(
            `SELECT id FROM chat_messages
             WHERE rowid > ? AND rowid <= ?
               AND (message LIKE '%;base64,%' OR message LIKE '%"image_base64"%')`
        )
        .all(afterRowid, upToRowid) as Array<{ id: string }>;
    return rows.map(r => r.id);
}
```

```typescript
// 修复代码：优先在 worker 线程只读连接上扫描
private scanMessagesOffThread(scan: 'legacyBase64Images' | 'nullMessageFields'): Promise<Array<string | number> | null> {
    return new Promise(resolve => {
        let worker: Worker;
        try {
            worker = new Worker(
                path.join(path.dirname(fileURLToPath(import.meta.url)), 'messageScan.worker.js'),
                { workerData: { dbPath: databaseService.getDatabasePath(), scan } }
            );
        } catch (error) {
            console.warn(`[MessageScan] ${scan}: worker unavailable, scanning on the main thread:`, error);
            resolve(null);
            return;
        }
        let settled = false;
        const finish = (values: Array<string | number> | null, why?: unknown) => {
            if (settled) return;
            settled = true;
            if (why) console.warn(`[MessageScan] ${scan}: worker failed, scanning on the main thread:`, why);
            void worker.terminate().catch(() => {});
            resolve(values);
        };
        worker.once('message', (msg: { ok: boolean; values?: Array<string | number>; error?: string }) =>
            msg.ok ? finish(msg.values ?? []) : finish(null, msg.error)
        );
        worker.once('error', err => finish(null, err));
        worker.once('exit', code => finish(null, `exited with code ${code}`));
    });
}
```

### 问题 2: NULL 字段回填每次启动都执行整表 UPDATE

**文件**: `electron/database-sqlite.ts`、`electron/server.ts`

**问题**：

`chat_messages.metadata IS NULL` 和 `updated_at IS NULL` 的回填修复原本放在 `createTables` 中，且每次启动无条件执行。由于 `metadata` 和 `updated_at` 没有索引，并且位于较大的 `message` 列之后，每个语句都会走过所有行的溢出链。提交说明量化：在 900 MB profile 上同步主进程耗时约 1.2–1.6 秒，首屏窗口前执行。

**修复**：

第一个提交将该回填标记为一次性迁移，只有未执行时才运行；第二个提交进一步将扫描移入 worker，并只在主线程对扫描到的 rowid 做定点更新。

```typescript
// 问题代码（修复前，每次启动都执行）
try {
    this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
} catch {}
try {
    this.sqlite.exec('UPDATE chat_messages SET updated_at = created_at WHERE updated_at IS NULL');
} catch {}

// Migration: Remove NOT NULL from chat_messages.metadata
try {
    this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
} catch {}
```

```typescript
// 修复代码：一次性迁移标记
const NULL_MESSAGE_FIELDS_FIX = 'chat_messages_null_metadata_updated_at_v1';
if (!this.hasMigrationRun(NULL_MESSAGE_FIELDS_FIX)) {
    try {
        this.sqlite.exec("UPDATE chat_messages SET metadata = '{}' WHERE metadata IS NULL");
        this.sqlite.exec('UPDATE chat_messages SET updated_at = created_at WHERE updated_at IS NULL');
        this.markMigrationComplete(NULL_MESSAGE_FIELDS_FIX);
    } catch (e) {
        console.warn('[DB] chat_messages NULL field fix failed; retrying next launch:', e);
    }
}
```

```typescript
// 修复代码：后续改为 worker 扫描 + rowid 精确修复
private async fixNullMessageFieldsOnce(): Promise<void> {
    const MIGRATION = 'chat_messages_null_metadata_updated_at_v1';
    if (databaseService.hasNamedMigrationRun(MIGRATION)) return;
    const startedAt = Date.now();
    const rowids = await this.scanMessagesOffThread('nullMessageFields');
    const fixed = rowids
        ? withDiagnosticOperation('job', 'job.nullMessageFields', () =>
              databaseService.fixNullMessageFieldsByRowids(rowids.map(Number))
          )
        : await this.walkMessageRowidsYielding(
              'job.nullMessageFields',
              (after, upTo) => databaseService.fixNullMessageFieldsInRange(after, upTo)
          );
    databaseService.markNamedMigrationComplete(MIGRATION);
    console.log(`[DB] chat_messages NULL field fix: ${fixed} row update(s) in ${Date.now() - startedAt}ms`);
}
```

### 问题 3: `/api/threads` 列表同步解析了不需要的大型 metadata

**文件**: `electron/database-sqlite.ts`

**问题**：

线程列表接口只需要侧边栏展示所需字段，但原列表查询返回了完整 `metadata`，其中包含 `activePath` 和 `savedTails`。在 6.6k 线程 profile 上，这些字段占 metadata 总量约 1.64 MB / 1.83 MB，解析它们使 `GET /api/threads` 同步主进程耗时 180–520 ms。

**修复**：

新增 `getThreadListItems()`，返回列表行时不读取 `activePath` 和 `savedTails`。修复后同一接口约 25 ms。

```typescript
// 修复代码：列表查询使用 json_remove 丢弃 activePath / savedTails
getThreadListItems(): ChatThread[] {
    if (!this.db) {
        throw new Error('Database not initialized');
    }
    return this.db
        .select({
            ...getTableColumns(chatThreads),
            metadata:
                sql`CASE WHEN json_valid(${chatThreads.metadata}) THEN json_remove(${chatThreads.metadata}, '$.activePath', '$.savedTails') ELSE ${chatThreads.metadata} END`.mapWith(
                    chatThreads.metadata
                ),
        })
        .from(chatThreads)
        .where(isNull(chatThreads.promptAppId))
        .orderBy(desc(chatThreads.isFavorited), desc(chatThreads.isFavoritePinned), desc(chatThreads.favoritePinnedOrder), desc(chatThreads.updatedAt))
        .all() as ChatThread[];
}
```

### 问题 4: 本地嵌入模型在主进程内运行且空闲后仍常驻

**文件**: `electron.vite.config.ts`、`electron/local-embedding-service.ts`、`electron/workers/embedding.worker.ts`

**问题**：

本地嵌入推理（transformers/onnx）没有独立到 worker 线程。首次 activity embed 后，主进程 RSS 从 577 MB 上升到约 1.9 GB，并且之后不回落。即使实现了空闲卸载，调度也存在缺陷：定时器按完整窗口重新设置，而不是基于模型实际空闲过期时间，导致模型可能多驻留接近一个完整窗口。

**修复**：

在构建配置中注册 `embedding.worker`，将本地嵌入推理移出主线程；同时精化空闲卸载调度，基于最近最少使用模型的实际过期时间计算下一次 sweep 延迟。

```typescript
// 修复代码：Vite / Electron worker 入口注册
'embedding.worker': path.resolve(__dirname, 'electron/workers/embedding.worker.ts'),
```

```typescript
// 问题代码：固定完整窗口后再调度
private scheduleIdleSweep(): void {
    if (this.idleTimer) return;
    this.idleTimer = setTimeout(() => {
        this.idleTimer = null;
        void this.unloadIdleModels();
    }, LocalEmbeddingService.IDLE_UNLOAD_MS);
    this.idleTimer.unref?.();
}

if (this.resident.size > 0) this.scheduleIdleSweep();
```

```typescript
// 修复代码：下一次 sweep 精确对齐 LRU 模型的过期时间
private scheduleIdleSweep(delayMs = LocalEmbeddingService.IDLE_UNLOAD_MS): void {
    if (this.idleTimer) return;
    this.idleTimer = setTimeout(() => {
        this.idleTimer = null;
        void this.unloadIdleModels();
    }, delayMs);
    this.idleTimer.unref?.();
}

if (this.resident.size > 0)
    this.scheduleIdleSweep(
        Math.max(
            1_000,
            Math.min(...this.resident.values()) + LocalEmbeddingService.IDLE_UNLOAD_MS - Date.now()
        )
    );
else if (this.loadingPromises.size === 0) this.backend.idle();
```

### 问题 5: activity_snapshots 索引在启动关键路径中同步构建

**文件**: `electron/database-sqlite.ts`

**问题**：

`idx_activity_snapshots_tier_time` 最初被放在 `createTables` 的索引列表里，随数据库初始化同步执行。构建该索引需要读取所有 snapshot 行，提交说明实测约 463 ms，冷缓存下会阻塞首屏窗口。

**修复**：

第二个提交将索引创建从 `createTables` 中移除，改为 `ensureActivitySnapshotTierTimeIndex()`，并在 `server.ts` 的启动步骤中于首屏之后调用。

```typescript
// 修复代码：索引不随 createTables 同步创建
'CREATE INDEX IF NOT EXISTS idx_activity_snapshots_session ON activity_snapshots(session_id, timestamp)',
'CREATE INDEX IF NOT EXISTS idx_activity_snapshots_storage_tier ON activity_snapshots(storage_tier)',
```

```typescript
// 修复代码：由延迟启动步骤显式创建
ensureActivitySnapshotTierTimeIndex(): void {
    if (!this.sqlite) throw new Error('Database not initialized');
    this.sqlite.exec(
        'CREATE INDEX IF NOT EXISTS idx_activity_snapshots_tier_time ON activity_snapshots(storage_tier, timestamp)'
    );
}
```

### 问题 6: 更新重启缺少确认路径，生命周期退出不可追踪

**文件**: `electron/auto-updater.ts`、`electron/lifecycleLog.ts`

**问题**：

本地 `POST /api/update/install` 可被 agent 或脚本调用，原先会直接进入 `quitAndInstall()`。用户在未确认的情况下可能被重启，正在运行的任务被中断。同时，每次启动和退出没有任何持久化日志，出现“Alma 自己退出”的报告后无法定位是谁发起的退出。

**修复**：

新增 `confirmAndQuitAndInstall(source)`，对非用户点击来源的更新安装请求弹出原生确认对话框；新增 `lifecycleLog.ts`，记录每次启动、退出请求和退出原因；首次更新检查从 3 秒推迟到 15 秒，避免与启动关键路径竞争。

```typescript
// 修复代码：/api/update/install 不再静默重启
export async function confirmAndQuitAndInstall(source: string): Promise<boolean> {
    if (installRequested) return true;
    const parent = BrowserWindow.getAllWindows().find(w => !w.isDestroyed() && w.isVisible());
    const options = {
        type: 'question' as const,
        buttons: ['Restart Now', 'Later'],
        defaultId: 1,
        cancelId: 1,
        message: 'Restart Alma to install the update?',
        detail: `Requested by ${source}. Running tasks will be interrupted.`,
    };
    const { response } = parent
        ? await dialog.showMessageBox(parent, options)
        : await dialog.showMessageBox(options);
    if (response !== 0) {
        AUTO_UPDATE_LOGGER.info(`quitAndInstall from ${source} declined by the user`);
        return false;
    }
    noteQuitReason(`update-install:${source}:confirmed`);
    quitAndInstall();
    return true;
}
```

```typescript
// 修复代码：首次更新检查推迟到启动后 15 秒
setTimeout(() => {
    updater.checkForUpdates().catch(error => {
        AUTO_UPDATE_LOGGER.error(`Failed to check for updates: ${error.message}`);
    });
}, 15_000);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7b2cd13a` | fix(main): 将多秒级主线程 stall 移出主线程，停止固定约 1.3 GB 嵌入模型内存；legacy base64 图片探测改为分片让出；NULL 回填一次性执行；启动步骤逐 tick 执行；线程列表去除 activePath/savedTails；嵌入模型 worker 化并空闲卸载；添加 lifecycle.log 和更新安装确认 |
| `fa3c7b83` | fix(desktop): 全表 chat_messages 扫描移入 worker；NULL 字段修复只执行一次；activity 索引延后至首屏后；嵌入模型空闲卸载调度精确对齐 LRU 过期时间 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **启动卡顿** | 高 | 全表扫描和整表 UPDATE 在首屏前同步执行，大 profile 下可达 1.2–4 秒 |
| **线程列表卡顿** | 高 | `GET /api/threads` 因解析 `activePath` / `savedTails` 同步阻塞 180–520 ms |
| **内存膨胀** | 严重 | 本地嵌入推理后主进程 RSS 从 577 MB 升至约 1.9 GB，且不回落 |
| **模型卸载延迟** | 中 | 空闲模型可能比预期多驻留最多一个完整窗口 |
| **更新中断风险** | 中 | 本地 API 可在用户未确认时触发重启，打断进行中任务 |
| **可观察性不足** | 低 | 退出原因无法追踪，难以诊断“应用自行退出”类问题 |

## 经验教训

### 1. 任何依赖数据量的全表扫描都不能放在 Electron 主进程关键路径

`chat_messages` 是核心高频表，`message` 列体积大且 `LIKE '%...%'` 无法使用索引。将这类扫描放在 `createTables` 或启动早期会造成随 profile 增长而恶化的同步主进程卡顿。

**行动项**: 对所有 `this.sqlite.exec` 和 `.prepare(...).all()` 的调用点做启动期 / 运行期性能审计，禁止在首屏前执行无上限全表扫描；重型扫描统一走 `worker_threads` 或分片让出。

### 2. 列表接口应返回最小必要字段，而不是完整领域对象

列表渲染只需要摘要字段，将 `activePath`、`savedTails` 这类每消息级记账数据一并返回会浪费 JSON 解析和序列化时间。修复后 381 ms 降至 25 ms，说明接口 DTO 设计对主进程性能影响极大。

**行动项**: 为列表 / 侧边栏类接口定义轻量 DTO，默认排除大 JSON 字段；在 API 测试中增加大 profile 下的响应时间断言。

### 3. 嵌入模型和大对象必须有明确生命周期策略

模型加载后固定占用约 1.3 GB 内存，这说明“加载后常驻”的模式在桌面端不可接受。必须将推理放入 worker / utilityProcess，并且空闲卸载定时器要基于真实 LRU 过期时间，而不是简单固定窗口。

**行动项**: 对所有常驻模型和大型缓存建立内存预算；在嵌入服务中监控 RSS，并测试“使用后空闲”场景下内存应回落到预期范围。

### 4. 可观察性是性能与稳定性工作的前置条件

新增的 `lifecycle.log` 和退出原因记录解决了“应用为何退出”不可追踪的问题，而 `responsivenessDiagnostics` / `heapWatcher` 则为后续主进程卡顿定位提供了量化依据。

**行动项**: 保持所有退出路径写入 `noteQuitReason`；将主进程响应性指标纳入本地日志或诊断包。

## 预防措施

### 短期

- [ ] 为 900 MB 及以上 profile 建立启动性能基线测试，覆盖 `GET /api/threads`、首屏可见时间、启动期索引创建延迟
- [ ] 在测试中增加 profile 数据量与 `getThreadListItems` 响应时间回归断言
- [ ] 检查当前仓库中是否还有未标记为 `worker` 的重型嵌入 / 模型推理调用
- [ ] 添加对 `/api/update/install` 的确认对话框集成测试
- [ ] 检查 `lifecycle.log` 在所有退出路径中是否完整记录

### 长期

- [ ] 将 SQLite 重扫描、模型推理、大 JSON 构建等高风险操作统一迁移到 `worker_threads` 或 `utilityProcess`
- [ ] 建立主进程同步阻塞预算：任何单次操作超过 50 ms 都必须异步化或移出主进程
- [ ] 设计并实现大 profile 启动性能演练，作为发布前的长期性能网关
- [ ] 对本地嵌入、activity 嵌入等内存占用模块建立长期 RSS 监控与告警

## 相关文档

- `electron.vite.config.ts` - 注册 `embedding.worker` 与 `messageScan.worker`
- `electron/auto-updater.ts` - 更新确认对话框、首次更新检查延迟、退出原因记录
- `electron/database-sqlite.ts` - 线程列表轻量化、分片扫描、NULL 修复执行一次、索引延迟构建
- `electron/lifecycleLog.ts` - 新增生命周期日志，记录启动、退出请求与退出原因
- `electron/local-embedding-service.test.ts` - 本地嵌入服务行为测试
- `electron/local-embedding-service.ts` - 空闲卸载调度精确化
- `electron/main.ts` - 主进程启动步骤串联
- `electron/model-capabilities.ts` - 模型能力相关配置
- `electron/server.ts` - 启动步骤、worker 扫描协调、fallback 逻辑
- `electron/services/activityEmbedder.ts` - Activity 嵌入服务
- `electron/services/heapWatcher.ts` - 堆内存监控异步化
- `electron/services/responsivenessDiagnostics.ts` - 主进程响应性诊断
- `electron/services/threadArchiver.ts` - 线程归档分块处理
- `electron/workers/embedding.worker.ts` - 本地嵌入 worker
- `electron/workers/messageScan.worker.ts` - 全表消息扫描 worker
- `src/services/chatApiClient.ts` - 前端聊天 API 客户端适配
- `postmortem/345-desktop-main-process-stalls.md` - 关联的桌面端主进程卡顿历史 postmortem