# Postmortem: 主进程内存暴涨与 OOM 排查修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-135 |
| **严重级别** | P1 - 高严重（核心功能不可用 / 应用主进程崩溃） |
| **影响范围** | 主要影响开发环境及工作区较重的用户，尤其是包含大量 workspaces / worktrees、GitHub PR 轮询活跃、且数据库中存在 legacy base64 图片消息的用户；表现为 Electron 主进程在启动后约 50 秒内内存暴涨并 OOM 崩溃 |
| **发生时间** | 2026-05-24 02:54 ~ 2026-05-24 03:59 |
| **持续时间** | 约 1 小时 5 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故表现为 Electron **主进程内存异常增长并最终触发 JavaScript heap out of memory**，导致应用在启动后较短时间内崩溃，用户无法正常进入或持续使用开发环境。最初从日志上看，问题与 `/api/workspaces/.../github/pr` 请求洪泛、高频 `gh` 子进程调用、以及主进程默认约 4GB 的 V8 堆上限有关，因此第一阶段采取了**临时缓解措施**：提高堆上限、降低 PR 轮询频率、减少子进程开销，并引入 heap watcher 做运行期观测。

但后续通过更高频率的 heap watcher 观测发现，主进程堆在启动初期保持稳定，直到 API Server 延迟触发的 `runLegacyImageMigrationOnce(200)` 执行时，发生一次性内存跳升。进一步定位确认，根因并非 PR 轮询本身，而是**历史图片迁移逻辑使用 `SELECT * ... LIMIT 200` 加 `.all()` 一次性把包含大型 base64 图片 JSON 的整行消息加载到 JS 堆中**。在单条消息 5–20MB、批量 200 条的情况下，可瞬时分配 1–4GB 内存，直接打满主进程堆并触发 OOM。

因此，本次事故本质上是一个**由批量数据装载策略错误引发的启动阶段主进程内存灾难性分配问题**；PR 轮询和 `gh` 调用放大了系统负载，但不是最终根因。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-24 02:54 | 首轮缓解：提升主进程堆上限、降低 PR 轮询频率、减少 `gh` 子进程开销 | `025432a2` |
| 2026-05-24 03:02 | 引入 heap watcher，并改用 `NODE_OPTIONS=--max-old-space-size=8192` 做有效堆上限设置，开始基于观测排查 OOM | `d1b8e4ec` |
| 2026-05-24 03:59 | 确认根因：legacy image migration 一次性加载 200 条大消息；改为只查 ID 后逐条迁移，彻底修复 | `45812ccb` |

## 根因分析

### 核心根因：历史图片迁移一次性物化大字段，导致启动阶段瞬时分配 1–4GB 堆内存

系统在 API Server 启动后，会延迟执行 legacy image migration，用于将消息 JSON 中嵌入的 base64 图片提取并持久化。原实现通过查询所有候选行并调用 `.all()` 一次性把完整 `message` 列加载进内存。由于该列本身可能嵌入整张图片的 base64 文本，单行可达到数 MB 到数十 MB。批量上限设置为 200 时，会在单个事件中把海量字符串一次性 materialize 到 V8 heap 中，造成主进程直接触顶。

这一设计问题具有以下特征：

1. **问题发生在启动后延迟任务中**，不是用户即时操作触发，因此很容易误判为“启动阶段持续泄漏”；
2. **数据库层使用了 `SELECT *` 和 `.all()`**，导致读取放大；
3. **大字段是 JSON 文本内嵌 base64 图片**，其内存占用远高于常规消息；
4. **批量大小（200）对普通文本消息看似合理，但对图片嵌入型数据完全不安全**。

---

### 问题 1: legacy image migration 使用 `SELECT *` + `.all()` 一次性加载大消息行

**文件**: `electron/server.ts`, `electron/database-sqlite.ts`

**问题**：迁移逻辑先调用 `findMessagesWithLegacyBase64Images(limit)` 拉取完整候选行，再逐条处理。由于每行的 `message` 列可能包含 5–20MB 的 base64 图片，`LIMIT 200` 会在短时间内把 1–4GB 数据载入主进程堆，直接导致 OOM。

```typescript
// 问题代码
const rows = databaseService.findMessagesWithLegacyBase64Images(limit);
if (rows.length === 0) {
    console.log('[ImageMigration] no legacy base64 image rows remaining');
    return;
}
let rewritten = 0;
for (const row of rows) {
    try {
        const before = row.message;
        const after = this.extractAndPersistImages(row, { persistToDb: true });
        if (after.message !== before) rewritten++;
    } catch (e) {
        console.error(`[ImageMigration] row ${row.id} failed:`, e);
    }
}
console.log(`[ImageMigration] swept ${rows.length} candidate row(s), rewrote ${rewritten}, took ${Date.now() - start}ms`);
```

**修复**：新增仅查询候选消息 ID 的轻量方法 `findMessageIdsWithLegacyBase64Images(limit)`，先做 cheap probe，然后在迁移阶段逐个 ID 拉取消息、处理、写回。这样主进程在任一时刻只承载单条消息的内存足迹，避免批量瞬时分配。

```typescript
// 修复代码
findMessageIdsWithLegacyBase64Images(limit: number): string[] {
    if (!this.db || !this.sqlite) {
        throw new Error('Database not initialized');
    }
    return this.db
        .select({ id: chatMessages.id })
        .from(chatMessages)
        .where(sql`${chatMessages.message} LIKE '%;base64,%'`)
        .limit(limit)
        .all()
        .map(r => r.id);
}
```

```typescript
// 修复代码
const ids = databaseService.findMessageIdsWithLegacyBase64Images(limit);
if (ids.length === 0) {
    console.log('[ImageMigration] no legacy base64 image rows remaining');
    return;
}
let rewritten = 0;
for (const id of ids) {
    try {
        const row = databaseService.getMessageById(id);
        if (!row) continue;
        const before = row.message;
        const after = this.extractAndPersistImages(row, { persistToDb: true });
        if (after.message !== before) rewritten++;
    } catch (e) {
        console.error(`[ImageMigration] row ${id} failed:`, e);
    }
}
console.log(`[ImageMigration] swept ${ids.length} candidate row(s), rewrote ${rewritten}, took ${Date.now() - start}ms`);
```

**为什么会发生**：

- 迁移任务的设计假设“批量 200 条”是安全的，但未考虑 `message` 字段并非轻量文本，而是可能嵌入整张图片；
- 查询接口缺少“仅探测 ID / 分页游标 / 流式读取”的内存安全模式；
- 启动延迟任务通常不在常规交互链路上，容易绕过性能回归测试与容量评估；
- 代码层面没有对“单行超大 JSON”做特殊防御。

---

### 问题 2: OOM 排查初期缺乏有效可观测性，导致容易把症状误认为根因

**文件**: `electron/main.ts`, `electron/services/heapWatcher.ts`, `package.json`

**问题**：在根因确认前，系统缺少覆盖主进程完整生命周期的堆观测能力，无法明确知道“内存何时开始增长、增长速度如何、是否在启动某个延迟任务时突增”。同时，最初尝试通过 `app.commandLine.appendSwitch('js-flags', '--max-old-space-size=8192')` 提升 Electron 主进程堆上限，但该方式对本场景未实际生效，OOM 日志仍显示主进程在约 4GB 触顶。

```typescript
// 问题代码
app.commandLine.appendSwitch('js-flags', '--max-old-space-size=8192');
```

**修复**：引入 `heapWatcher`，作为主进程启动最早执行的诊断组件，定期记录 `heapUsed / heapTotal / rss / external / arrayBuffers`，并在阈值超过时自动写入 heap snapshot。之后确认 `NODE_OPTIONS=--max-old-space-size=8192` 才是 Electron 主进程可靠生效的堆上限设置方式，并在 `package.json` 的 `dev` / `start` 脚本中统一配置。

```typescript
// 修复代码
import { startHeapWatcher } from './services/heapWatcher';
```

```typescript
// 修复代码
startHeapWatcher();
logStartup('Heap watcher armed');
```

```typescript
// 修复代码
"dev": "NODE_OPTIONS=--max-old-space-size=8192 electron-vite dev --watch",
"start": "NODE_OPTIONS=--max-old-space-size=8192 electron-vite dev",
```

后续在确认存在快速尖峰分配后，又进一步把 watcher 调整为更高采样密度与更低 snapshot 阈值，以便在崩溃前抓住瞬时增长：

```typescript
// 修复代码
startHeapWatcher({ pollMs: 250, snapshotThresholdBytes: 500 * 1024 * 1024 });
logStartup('Heap watcher armed');
```

`heapWatcher` 的核心逻辑如下：

```typescript
// 修复代码
process.stderr.write(
    `[heap] used=${fmt(used)} total=${fmt(total)} rss=${fmt(rss)} ext=${fmt(ext)} ab=${fmt(ab)} ` +
        `Δused=${grew >= 0 ? '+' : ''}${fmt(grew)} in ${dt}ms ` +
        `(limit=${fmt(stats.heap_size_limit)})\n`
);
```

```typescript
// 修复代码
if (used > threshold && snapshotsTaken < maxSnapshots) {
    snapshotsTaken += 1;
    const fp = path.join(snapDir, `main-${new Date().toISOString().replace(/[:.]/g, '-')}-${fmt(used).replace(' ', '')}.heapsnapshot`);
    process.stderr.write(`[heap] !!! threshold crossed — writing snapshot to ${fp} ...\n`);
    try {
        v8.writeHeapSnapshot(fp);
        process.stderr.write(`[heap] ✓ snapshot ${snapshotsTaken}/${maxSnapshots} written\n`);
    } catch (err) {
        process.stderr.write(`[heap] snapshot failed: ${String(err)}\n`);
    }
}
```

**为什么会发生**：

- 在没有 heap timeline 的情况下，日志中的 PR 请求洪泛容易被误认成根因；
- Electron / Node 的运行参数注入机制在主进程上有实现细节，错误的设置方式会让“提升堆上限”看似已做，实际无效；
- 排查过程如果没有“先观测再结论”，容易先做 feature disable 之类的猜测性修改，增加噪音。

---

### 问题 3: GitHub PR 轮询策略过于激进，放大主进程压力并干扰问题定位

**文件**: `src/components/ProjectSidebar.tsx`, `src/components/artifacts/git/GitPRSection.tsx`

**问题**：在 workspace 数量较多（30+）时，侧边栏与 PR 区域会高频触发数据拉取。`ProjectSidebar` 中批量拉取 merged state 的并发度较高，且有 `revalidateOnFocus`；`GitPRSection` 对 PR 状态与 CI 检查采用较短轮询周期。这些轮询虽然不是最终根因，但会造成大量 `/api/workspaces/.../github/pr` 请求及 `gh` 调用，增加 CPU、FD、缓冲区和主进程对象树压力，掩盖真正的 OOM 来源。

```typescript
// 问题代码
const batchSize = 4;
```

```typescript
// 问题代码
revalidateOnFocus: true,
dedupingInterval: 30000, // 30 seconds deduping
refreshInterval: 60000, // Refresh every 60 seconds
```

```typescript
// 问题代码
if (data?.state === 'OPEN' && data?.checksStatus !== 'SUCCESS') {
    return 15000; // 15 seconds
}
if (data?.state === 'OPEN') {
    return 60000; // 60 seconds
}
return 0; // No polling for merged/closed PRs or when no PR exists
```

**修复**：降低并发、延长轮询间隔、关闭 focus revalidate，并加入 deduping，确保 PR 相关信息维持“松实时”而不是“准实时”。

```typescript
// 修复代码
const batchSize = 2;
```

```typescript
// 修复代码
revalidateOnFocus: false,
dedupingInterval: 5 * 60_000, // 5 minutes
refreshInterval: 5 * 60_000, // 5 minutes
```

```typescript
// 修复代码
refreshInterval: data => {
    if (data?.state === 'OPEN' && data?.checksStatus !== 'SUCCESS') {
        return 60_000; // 1 minute while CI is running
    }
    if (data?.state === 'OPEN') {
        return 5 * 60_000; // 5 minutes once checks pass
    }
    return 0; // No polling for merged/closed PRs
},
revalidateOnFocus: false,
dedupingInterval: 30_000,
```

**为什么会发生**：

- 产品上默认把 PR 状态视为“实时信息”，但在大量 workspaces 场景下，这种策略的边际收益很低；
- SWR / 轮询配置在单 workspace 下表现正常，在 30+ workspaces 场景中会形成乘法级放大；
- 高频轮询让排查者先看到请求洪泛，从而优先怀疑 networking / subprocess，而不容易想到延迟任务里的数据库读取模式。

---

### 问题 4: `gh` 子进程调用成本偏高，且 stdout 拼接方式存在 O(n²) 内存压力风险

**文件**: `electron/githubService.ts`

**问题**：早期实现通过 `spawn(..., { shell: true })` 运行 `gh`，每次命令都会额外启动一层 `/bin/sh`。在高频轮询下，这会增加子进程数量、文件描述符和缓冲占用。同时，stdout/stderr 使用字符串累加：

```typescript
// 问题代码
const ghProcess = spawn('gh', args, {
    cwd,
    env: { ...process.env },
    shell: true,
});

let stdout = '';
let stderr = '';

ghProcess.stdout.on('data', data => {
    stdout += data.toString();
});

ghProcess.stderr.on('data', data => {
    stderr += data.toString();
});
```

以及：

```typescript
// 问题代码
const ghProcess = spawn('gh', args, {
    cwd,
    env: { ...process.env },
    shell: true,
});

let stdout = '';
let stderr = '';

ghProcess.stdout.on('data', data => {
    stdout += data.toString();
});

ghProcess.stderr.on('data', data => {
    stderr += data.toString();
});
```

在大输出场景下，`string += chunk` 会在 V8 中产生较高的重分配和复制成本，可能导致 O(n²) 级别的堆压力。

**修复**：第一步先关闭 shell 包装，减少子进程层级：

```typescript
// 修复代码
const ghProcess = spawn('gh', args, {
    cwd,
    env: { ...process.env },
    shell: false,
});
```

第二步改为 `Buffer[]` 累积，结束时一次 `Buffer.concat`，同时对 stdout 总字节数施加 8MB 上限，防止异常输出直接拖垮主进程。

```typescript
// 修复代码
const GH_MAX_OUTPUT_BYTES = 8 * 1024 * 1024; // 8 MB
```

```typescript
// 修复代码
const stdoutChunks: Buffer[] = [];
const stderrChunks: Buffer[] = [];
let stdoutLen = 0;
let aborted = false;

ghProcess.stdout.on('data', (data: Buffer) => {
    if (aborted) return;
    stdoutLen += data.length;
    if (stdoutLen > GH_MAX_OUTPUT_BYTES) {
        aborted = true;
        try {
            ghProcess.kill('SIGKILL');
        } catch {
            /* tolerate */
        }
        reject(
            new Error(`gh ${args[0] ?? '?'} output exceeded ${(GH_MAX_OUTPUT_BYTES / 1024 / 1024).toFixed(0)}MB — aborted to avoid OOM (cwd=${cwd})`)
        );
        return;
    }
    stdoutChunks.push(data);
});

ghProcess.stderr.on('data', (data: Buffer) => {
    if (stderrChunks.length < 256) stderrChunks.push(data);
});

ghProcess.on('close', code => {
    if (aborted) return;
    if (code === 0) {
        const result = Buffer.concat(stdoutChunks).toString('utf8');
        resolve(result);
    } else {
        const stderr = Buffer.concat(stderrChunks).toString('utf8');
        reject(new Error(stderr || `gh command failed with code ${code}`));
    }
});
```

`runGhWithStderr` 也采用相同策略：

```typescript
// 修复代码
const stdoutChunks: Buffer[] = [];
const stderrChunks: Buffer[] = [];
let stdoutLen = 0;
let aborted = false;

ghProcess.stdout.on('data', (data: Buffer) => {
    if (aborted) return;
    stdoutLen += data.length;
    if (stdoutLen > GH_MAX_OUTPUT_BYTES) {
        aborted = true;
        try {
            ghProcess.kill('SIGKILL');
        } catch {
            /* tolerate */
        }
        reject(
            new Error(`gh ${args[0] ?? '?'} output exceeded ${(GH_MAX_OUTPUT_BYTES / 1024 / 1024).toFixed(0)}MB — aborted to avoid OOM (cwd=${cwd})`)
        );
        return;
    }
    stdoutChunks.push(data);
});

ghProcess.stderr.on('data', (data: Buffer) => {
    if (stderrChunks.length < 256) stderrChunks.push(data);
});

ghProcess.on('close', code => {
    if (aborted) return;
    const stdout = Buffer.concat(stdoutChunks).toString('utf8');
    const stderr = Buffer.concat(stderrChunks).toString('utf8');
    if (code === 0 || stdout || stderr) {
        resolve({ stdout, stderr });
    }
});
```

**为什么会发生**：

- `gh` 命令输出通常较小，因此字符串累加在常规场景下不会暴露问题；
- 但当轮询密集、workspace 数量多、或者某次输出异常时，主进程会承受不成比例的内存复制成本；
- 子进程包装层和输出缓冲策略都缺少“面向异常规模”的保护。

---

### 问题 5: 初期“提高堆上限”属于必要缓解，但不能替代根因修复

**文件**: `electron/main.ts`, `package.json`

**问题**：在 root cause 未确认前，首先尝试扩大主进程 V8 old-space ceiling，目的是给用户争取可启动时间和排查窗口。这一步在事故处理中是合理的，但如果停留在这里，等于把“原子性大分配”问题推迟而不是解决。更重要的是，第一次通过 `app.commandLine.appendSwitch` 的设置实际上没有达到预期效果。

```typescript
// 问题代码
app.commandLine.appendSwitch('js-flags', '--max-old-space-size=8192');
```

**修复**：通过 `NODE_OPTIONS` 使用文档支持的方式设置主进程堆上限，同时保留这一步作为缓解措施，而不是最终解决方案。

```typescript
// 修复代码
"dev": "NODE_OPTIONS=--max-old-space-size=8192 electron-vite dev --watch",
"start": "NODE_OPTIONS=--max-old-space-size=8192 electron-vite dev",
```

在根因确认后，`electron/main.ts` 中错误路径被移除：

```typescript
// 修复代码
// （已删除）app.commandLine.appendSwitch('js-flags', '--max-old-space-size=8192');
```

**为什么会发生**：

- 面对 OOM，提升堆上限常常是第一反应，但它只是“延长失败时间”，不能解决一次性超大分配；
- Electron 主进程参数注入有特定推荐方式，不恰当的设置会制造“已经缓解”的错觉；
- 如果没有观测数据支持，缓解措施很容易掩盖问题而不是帮助定位问题。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d1b8e4ec` | diag(perf): heap watcher + working --max-old-space-size for OOM hunt |
| `025432a2` | fix(perf): bump main-process heap + throttle PR polling |
| `45812ccb` | fix(perf): legacy image migration was loading 4GB into heap |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用启动失败** | 严重 | 主进程在启动后约 50 秒内触发 OOM，用户无法稳定进入开发环境 |
| **核心功能不可用** | 严重 | Electron 主进程崩溃会导致 API Server、IPC、窗口管理等核心能力全部中断 |
| **高资源占用** | 高 | 在崩溃前出现主进程内存暴涨，可能伴随系统卡顿、风扇转速上升、整体机器性能下降 |
| **GitHub / PR 相关功能退化** | 中 | 在缓解阶段，PR merged state 与 CI 状态改为“松实时”，更新延迟由秒级上升至分钟级 |
| **开发调试效率下降** | 高 | 用户无法启动 `pnpm dev` 或在短时间内被迫重启，直接影响功能验证与开发节奏 |
| **潜在数据处理中断** | 中 | 启动阶段迁移任务因主进程崩溃中止，历史图片迁移无法完成 |

## 经验教训

### 1. 对“大字段 + 批量 `.all()`”必须默认视为危险操作

数据库中的“单条记录”并不等于“轻量对象”。当列中存储的是 JSON、大文本、base64、嵌入图片或日志内容时，`SELECT *` 加 `.all()` 在批量查询中极易造成瞬时内存爆炸。尤其是在 Node / Electron 主进程这种对内存上限更敏感的运行环境里，任何批量 materialization 都应被视为高风险。

**行动项**: 为数据库访问建立内存安全规范：禁止在未知大字段表上直接使用 `SELECT * ... LIMIT N` + `.all()`，必须优先使用“只查主键 + 逐条拉取”或流式读取模式。

### 2. 先建立观测，再下结论

本次事故早期日志中最显眼的是 PR 请求洪泛，因此很容易先把排查重心放在 polling、diff-stats、插件或 activity recorder 上。真正的突破来自于 heap watcher 对**启动时间轴**的刻画：堆在前 30 多秒稳定，直到某个延迟任务触发时发生突增。这个时间相关性直接缩小了问题范围。

**行动项**: 为 Electron 主进程建立标准化的性能排查工具箱，包括 heap watcher、自动 heap snapshot、关键延迟任务打点、子进程计数与内存日志。

### 3. 缓解措施要做，但必须明确标注“不是根因修复”

提高堆上限、延长轮询周期、降低并发度，这些都是必要的止血手段，可以帮助用户先恢复可用性并为排查争取空间。但如果没有明确记录“这是缓解，不是修复”，团队很容易在“问题没那么容易复现了”之后停止深入分析，留下未来再次爆炸的隐患。

**行动项**: 在事故处理中区分“mitigation”与“root cause fix”，要求每个临时措施都附带退出条件和后续验证计划。

### 4. 子进程输出处理也需要容量边界

即使最终根因不是 `gh` 输出，`string += chunk` 这类写法在长输出场景下也存在明显的堆放大风险。CLI 集成代码常被视作外围能力，实际却运行在主进程内，一旦没有输出上限与缓冲策略，会直接影响整个应用稳定性。

**行动项**: 为所有主进程子进程封装统一 runner：默认 `shell:false`、Buffer 累积、输出上限、stderr 截断、超时与 kill 策略。

## 预防措施

### 短期

- [ ] 为 `runLegacyImageMigrationOnce` 增加集成测试，覆盖“200 条候选消息，每条包含 5–20MB base64 图片”的极端场景
- [ ] 为数据库访问层增加代码审查规则：在包含大字段的表上禁止直接使用 `SELECT *` 批量 `.all()`
- [ ] 保留 `heapWatcher` 作为可开关的诊断能力，并在开发环境默认开启
- [ ] 为延迟启动任务增加统一日志，记录触发时间、耗时、处理行数与内存变化
- [ ] 监控 `gh` 子进程失败率、输出超限中断次数与平均输出大小，验证新限制是否合理

### 长期

- [ ] 重构历史数据迁移框架，统一采用游标 / 分页 / 逐条处理模式，避免任何“全量拉取后处理”的实现
- [ ] 为 Electron 主进程建立标准性能预算，包括启动阶段内存峰值、后台任务峰值、子进程数上限
- [ ] 建立 OOM 预防测试：在 CI 或本地诊断模式下执行启动阶段任务并采集 heap timeline，防止回归
- [ ] 统一抽象主进程外部命令执行层，提供输出限流、内存保护、超时控制、审计日志
- [ ] 对所有“延迟执行的启动任务”建立清单和分级，要求明确资源模型与失败回退策略

## 相关文档

- `electron/main.ts` - 主进程启动逻辑、heap watcher 初始化、主进程堆参数相关处理
- `electron/services/heapWatcher.ts` - 主进程堆观测、周期日志、自动 heap snapshot 诊断工具
- `package.json` - `dev` / `start` 脚本中的 `NODE_OPTIONS=--max-old-space-size=8192`
- `electron/server.ts` - `runLegacyImageMigrationOnce` 根因修复，改为按 ID 逐条迁移
- `electron/database-sqlite.ts` - 新增 `findMessageIdsWithLegacyBase64Images(limit)`，避免一次性加载大字段
- `electron/githubService.ts` - `gh` 子进程执行优化：`shell:false`、Buffer 累积、输出上限保护
- `src/components/ProjectSidebar.tsx` - 工作区 PR merged state 批量拉取节流与轮询频率调整
- `src/components/artifacts/git/GitPRSection.tsx` - PR 状态与 CI 检查轮询策略调整，降低主进程持续压力