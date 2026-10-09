# Postmortem: 文件监听导致主进程内存问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-288 |
| **严重级别** | P1 - 高 (主进程内存耗尽，应用崩溃/无响应) |
| **影响范围** | 所有使用大型工作区（>10 万文件）且开启文件监听/快照功能的用户 |
| **发生时间** | 2026-10-09 00:13 ~ 00:46 |
| **持续时间** | 约 33 分钟（从第一个修复提交到第二个修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

在大型工作区（例如包含 71.6 万个文件的项目）中，Alma 主进程出现严重的内存泄漏与堆耗尽问题。具体表现为：

1. **每条用户消息触发全量快照扫描**：每次发送消息都会完整扫描工作区，构建文件索引、拷贝副本、缓存 mtime 等，每个路径在堆中被多次复制，单次 30 秒采样即可使主进程堆增加约 2 GB。
2. **文件洪峰导致事件风暴**：当工作区短时间内新增大量文件（例如一次性解压 5.6 万个文件），文件监视器为每个文件分配一个计时器、一次 stat 调用、一条日志和一条 WebSocket 消息。每次突发还会触发两次未设上限的全树重建（WebSocket 推送和渲染进程的 HTTP 刷新），两次重建可能重叠执行。
3. **主进程达到 V8 4 GB 堆上限**：Electron 的指针压缩机制将主进程堆硬性限制在 4 GB，即使启动参数指定 `--max-old-space-size=8192` 也被忽略。最终主进程堆耗尽，应用消失或无响应。

此问题由 Discord 用户 xhxgr 报告，属于大型工作区场景下的严重性能与稳定性故障。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-09 00:13:16 | fix(main): keep a file flood from filling the main heap (Discord: xhxgr) | `1ff08c5f` |
| 2026-10-09 00:46:41 | fix(main): don't snapshot a huge workspace on every message (Discord: xhxgr) | `c02f8e82` |

## 根因分析

### 问题 1：文件监视器缺少洪峰保护机制

**文件**: `electron/fileWatcher.ts`

**问题**：文件监视器对每个文件变更事件独立创建防抖计时器，没有任何并发上限或聚合机制。当工作区发生文件洪峰（如构建、解压、代理写入数万文件）时，系统会为每个文件分配一个计时器、一次 stat 操作、一条日志和一条 WebSocket 消息。每个事件还会触发文件树重建，而 WebSocket 推送和渲染进程的 HTTP 刷新可能同时发起两次未加限制的全树扫描，造成严重的内存与 CPU 压力。

```typescript
// 问题代码 —— 无上限的逐文件事件处理
const debounceKey = `${workspaceId}:${relativePath}`;
const existingTimer = this.debounceTimers.get(debounceKey);
if (existingTimer) {
    clearTimeout(existingTimer);
}

this.debounceTimers.set(
    debounceKey,
    setTimeout(() => {
        this.debounceTimers.delete(debounceKey);
        this.handleFileChange(workspaceId, workspacePath, relativePath, eventType);
    }, 100)
);
```

**修复**：引入洪峰检测与降级机制。当待处理路径数超过 `500` 时，工作区进入洪峰模式，丢弃逐文件事件，改为在 1 秒静默后（或最长 5 秒强制）发出一个粗粒度“树已变更”事件。同时增加 `markFileTreeDirty` 标记树已更新，供共享构建逻辑使用。

```typescript
// 修复代码 —— 洪峰保护
const FLOOD_PENDING_CAP = 500;
const FLOOD_QUIET_MS = 1000;
const FLOOD_MAX_WAIT_MS = 5000;

// 事件处理入口
markFileTreeDirty(workspacePath);
if (this.floodTimers.has(workspaceId) || (this.pendingCounts.get(workspaceId) ?? 0) >= FLOOD_PENDING_CAP) {
    this.enterFlood(workspaceId);
    return;
}
```

配合新增的 `enterFlood` 方法，等待静默期后发出空路径事件，通知调用方重新读取文件树。实测：5.6 万文件涌入时，事件数从 56,058 次降至 2 次，全树构建从 42 次降至 4 次。

---

### 问题 2：文件树构建无条目上限且并发重复构建

**文件**: `electron/fileWatcher.ts`

**问题**：`buildFileTree` 递归扫描工作区时没有任何节点数量限制，且每次调用都会独立遍历整个文件系统。在大型工作区中，生成的节点/字符串图巨大，导致堆内存激增。WebSocket 推送和 HTTP 刷新每次突发都会分别调用 `buildFileTree`，两个未去重的全量遍历可能重叠执行，进一步扩大内存占用。

```typescript
// 问题代码 —— 无上限、无共享的递归遍历
export async function buildFileTree(workspacePath: string, relativePath: string = '', options: BuildFileTreeOptions = {}): Promise<FileTreeNode[]> {
    const { showHiddenFiles = false } = options;
    const nodes: FileTreeNode[] = [];
    for (const entry of entries) {
        if (!showHiddenFiles && entry.name.startsWith('.')) continue;
        if (entry.isDirectory()) {
            const children = await buildFileTree(workspacePath, entryRelativePath, options);
            nodes.push({ ... });
        } else {
            nodes.push({ ... });
        }
    }
    return nodes;
}
```

**修复**：引入 `FILE_TREE_MAX_ENTRIES = 20_000` 的条目预算限制，递归时共享预算，超过后截断并警告。同时新增 `buildFileTreeShared`，为同一工作区/选项组合提供并发去重：在构建进行中若树未变更，后续调用直接复用相同 Promise；若树已变更，则排队一个重新构建。

```typescript
// 修复代码 —— 条目预算 + 共享构建
export const FILE_TREE_MAX_ENTRIES = 20_000;

export async function buildFileTree(
    workspacePath: string,
    relativePath: string = '',
    options: BuildFileTreeOptions = {},
    budget: { left: number; warned?: boolean } = { left: options.maxEntries ?? FILE_TREE_MAX_ENTRIES }
): Promise<FileTreeNode[]> {
    for (const entry of entries) {
        if (budget.left <= 0) {
            if (!budget.warned) {
                budget.warned = true;
                console.warn(`[FileTree] ${workspacePath}: over ${options.maxEntries ?? FILE_TREE_MAX_ENTRIES} entries, tree truncated`);
            }
            break;
        }
        // ...
        if (entry.isDirectory()) {
            budget.left--;
            const children = await buildFileTree(workspacePath, entryRelativePath, options, budget);
            // ...
        }
    }
}
```

---

### 问题 3：快照服务在每条消息时进行全量工作区扫描

**文件**: `electron/snapshotService.ts`

**问题**：`createSnapshot` 在每次用户消息时都会执行 `scanWorkspace()`，完整扫描工作区并构建全量文件索引。在 71.6 万文件的工作区中，每个路径被多次复制（文件列表、索引、副本、mtime 缓存、格式化 JSON），单次扫描消耗约 1 GB 主进程堆。若多个对话轮流触发扫描，堆内存叠加迅速接近 4 GB 上限。同时索引与快照 JSON 使用 `JSON.stringify(..., null, 2)` 缩进格式，进一步增加字符串体积。

```typescript
// 问题代码 —— 每次消息都全量扫描
async createSnapshot(message: string): Promise<Snapshot> {
    await this.initialize();
    const timestamp = new Date().toISOString();
    // ...
    const newIndex = await this.scanWorkspace();
    const diff = this.calculateDiff(this.currentIndex || {}, newIndex);
    // ...
}

private async scanWorkspace(): Promise<FileIndex> {
    // 递归遍历整个工作区，无文件数上限
    await collectFiles(this.workspaceRoot);
    // 处理所有文件，生成完整索引
    return index;
}

// JSON 使用缩进格式
await fs.writeFile(this.currentIndexPath, JSON.stringify(this.currentIndex || {}, null, 2));
await fs.writeFile(snapshotPath, JSON.stringify(snapshot, null, 2));
```

**修复**：引入 `MAX_SNAPSHOT_FILES = 100_000` 上限，超过则跳过快照并抛出 `SnapshotTooLargeError`，同时在 10 分钟内不再尝试扫描。`createSnapshot` 增加 `inFlight` 共享机制，并发调用复用同一个扫描 Promise。`scanWorkspace` 返回 `FileIndex | null`，在收集文件时逐层累加文件数，超过上限立即停止并返回 null。`scanWorkspaceOrThrow` 用于回滚/差异比对，确保不会将跳过的扫描误认为空工作区。JSON 序列化改为紧凑格式（不带缩进）。

```typescript
// 修复代码 —— 上限、共享扫描、高速回退
export class SnapshotTooLargeError extends Error {
    constructor(workspaceRoot: string) {
        super(`Workspace ${workspaceRoot} has more than ${SnapshotService.MAX_SNAPSHOT_FILES} files; snapshots are off for it`);
        this.name = 'SnapshotTooLargeError';
    }
}

static MAX_SNAPSHOT_FILES = 100_000;
private static readonly TOO_LARGE_RETRY_MS = 10 * 60 * 1000;
private tooLargeAt = 0;
private inFlight: Promise<Snapshot> | null = null;

async createSnapshot(message: string): Promise<Snapshot> {
    if (this.inFlight) return this.inFlight;
    const run = this.createSnapshotOnce(message);
    this.inFlight = run;
    try {
        return await run;
    } finally {
        this.inFlight = null;
    }
}

private async createSnapshotOnce(message: string): Promise<Snapshot> {
    if (this.tooLargeAt && Date.now() - this.tooLargeAt < SnapshotService.TOO_LARGE_RETRY_MS) {
        throw new SnapshotTooLargeError(this.workspaceRoot);
    }
    await this.initialize();
    // ...
    const newIndex = await this.scanWorkspace();
    if (!newIndex) {
        this.tooLargeAt = Date.now();
        throw new SnapshotTooLargeError(this.workspaceRoot);
    }
    this.tooLargeAt = 0;
    // ...
}

private async scanWorkspace(): Promise<FileIndex | null> {
    let fileCount = 0;
    let tooLarge = false;
    const collectFiles = async (dir: string): Promise<void> => {
        if (tooLarge) return;
        // ...
        fileCount += files.length;
        if (fileCount > SnapshotService.MAX_SNAPSHOT_FILES) {
            tooLarge = true;
            return;
        }
        // ...
    };
    // ...
    if (tooLarge) {
        console.warn(`[Snapshot] ${this.workspaceRoot}: over ${SnapshotService.MAX_SNAPSHOT_FILES} files, snapshot skipped (${collectDuration}ms)`);
        return null;
    }
    // ...
}
```

基准测试（15 万文件，两个并发对话）：峰值内存从 497 MB / 55 秒 降至 97 MB / 2 秒。

---

### 问题 4：无效的主进程堆内存启动参数

**文件**: `electron/main.ts`

**问题**：启动参数中使用了 `--max-old-space-size=8192` 试图将主进程堆提高到 8 GB，但 Electron 的指针压缩 cage 将主进程堆硬性限制为 4 GB，该参数完全无效。实测即使传入 8192，实际值仍为 4096。此错误的参数配置造成一种虚假的安全感，掩盖了内存耗尽的真实风险。

**修复**：移除无效的 `--max-old-space-size` 开关，明确接受 4 GB 上限，转而通过应用层防护（洪峰控制、上限裁剪、共享扫描）控制内存使用。

---

### 问题 5：文件树遍历未排除内部元数据目录

**文件**: `electron/fileWatcher.ts`（commit `c02f8e82` 中同步修复）

**问题**：`buildFileTree` 即使启用隐藏文件显示，也没有排除 Alma 自身的对象存储目录 `.alma-snapshots` 和 Git 目录 `.git`。在活跃工作区中，`.alma-snapshots` 可能包含数十万文件，这些并非用户文件树的一部分，但会被遍历并计入索引，进一步加剧内存问题。

```typescript
// 问题代码 —— 未排除内部目录
if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === 'build' || entry.name === '.next' || entry.name === '.cache') {
    continue;
}
```

**修复**：在跳过列表中增加 `.alma-snapshots` 和 `.git`。

```typescript
// 修复代码
if (
    entry.name === 'node_modules' ||
    entry.name === 'dist' ||
    entry.name === 'build' ||
    entry.name === '.next' ||
    entry.name === '.cache' ||
    entry.name === '.alma-snapshots' ||
    entry.name === '.git'
) {
    continue;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1ff08c5f` | fix(main): keep a file flood from filling the main heap (Discord: xhxgr) — 添加文件监视器洪峰保护、文件树构建上限与共享构建、移除无效堆大小参数 |
| `c02f8e82` | fix(main): don't snapshot a huge workspace on every message (Discord: xhxgr) — 为快照服务添加文件数上限、并发共享扫描、紧凑 JSON、排除内部目录 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 严重 | 主进程堆耗尽，应用直接消失或无响应 |
| **性能严重下降** | 高 | 每条消息、每次文件变动都触发全量扫描，UI 卡顿、响应缓慢 |
| **大型工作区功能不可用** | 高 | 超过 10 万文件的工作区无法使用快照功能；超过 2 万条目的文件树被截断 |
| **资源浪费** | 中 | 文件洪峰期间产生大量无意义的计时器、日志、WebSocket 消息 |
| **数据不完整（trade-off）** | 中 | 文件树截断后侧边栏无法完整浏览所有文件；快照跳过导致回滚功能在超大工作区被禁用 |

## 经验教训

### 1. 所有递归/全量操作必须设置预算上限

任何遍历文件系统、生成大型数据结构的操作都必须有明确的条目数或内存上限。本次事故中 `buildFileTree` 和 `scanWorkspace` 均无上限，导致单个工作区即可拖垮整个主进程。

**行动项**: 审查所有文件系统遍历与全量数据生成代码，统一引入预算参数和上限常量；为可能超限的场景提供降级方案而非直接失败。

### 2. 并发场景必须对昂贵操作进行合并与去重

多个调用方（WebSocket 推送、HTTP 刷新、多个对话轮流）可能同时触发相同的昂贵操作（文件树构建、快照扫描）。本次事故中这些操作完全没有去重，导致内存叠加。通过 `inFlight` promise 共享和 generation 校验，可以有效避免重复工作量。

**行动项**: 建立统一模式，对同一工作区/资源的昂贵异步操作使用共享 Promise 与变更版本号；在调用处直接复用进行中的操作。

### 3. 理解运行时环境的硬性限制

Electron 的 V8 指针压缩将主进程堆限制在 4 GB，`--max-old-space-size` 参数无效。开发者必须了解底层运行时约束，避免依赖不生效的配置。

**行动项**: 在架构文档中明确 Electron/V8 内存模型与限制；在 CI 中增加内存压力测试，模拟大型工作区场景；移除所有无效的堆大小配置项。

### 4. 文件监视器需要洪峰保护与降级策略

文件系统事件具有突发性，必须设计聚合与降级机制，避免事件风暴拖垮系统。通过洪峰模式将大量逐文件事件合并为粗粒度刷新，是有效的防护手段。

**行动项**: 为其他事件驱动模块（如 WebSocket 推送、日志记录）评估类似洪峰保护需求；将本次实现的洪峰检测模式抽象为可复用工具。

## 预防措施

### 短期

- [ ] 添加针对大型工作区（>10 万文件）和文件洪峰的集成测试，确保内存峰值在安全范围内
- [ ] 审查所有 `fs.readdir` / 递归遍历 / 全量数据生成代码，确认有无预算上限
- [ ] 在主进程添加堆使用量监控与告警，当堆超过 3 GB 时记录警告
- [ ] 在文档中明确说明大型工作区的限制（快照上限 10 万文件、文件树上限 2 万条目）

### 长期

- [ ] 将文件快照和文件树构建迁移至 Worker 线程或子进程，避免阻塞主进程堆
- [ ] 实现文件树的增量构建与分页加载，不再一次性加载整个树
- [ ] 设计基于数据库的持久化工作区索引，避免在内存中多次复制路径信息
- [ ] 在 CI 中引入内存压力测试场景（模拟 50 万文件工作区、突发 5 万文件创建）

## 相关文档

- `electron/fileWatcher.ts` - 文件监视器与文件树构建逻辑（洪峰保护、条目上限、共享构建、目录排除）
- `electron/snapshotService.ts` - 快照服务（文件数上限、共享扫描、紧凑 JSON）
- `electron/snapshotService.cap.test.ts` - 快照上限与共享扫描测试
- `electron/fileWatcher.flood.test.ts` - 文件洪峰保护与共享构建测试
- `electron/main.ts` - 主进程入口（移除无效堆参数）
- `electron/references/providers.ts` - 相关引用提供者
- `electron/server.ts` - 服务端处理逻辑（WebSocket/HTTP 刷新触发点）