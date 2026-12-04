# Postmortem: 工作区差异查看器修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-209 |
| **严重级别** | P1 - 严重 (功能不可用 / 数据可见性错误) |
| **影响范围** | 所有使用工作区差异查看器（Changes 面板）的用户，尤其是执行过多次写入、编辑同一路径的用户，以及展开文件查看差异的用户 |
| **发生时间** | 2026-08-28 20:38 ~ 2026-08-28 22:16 |
| **持续时间** | 约 1 小时 38 分钟（首个修复 commit 到最后一个修复 commit） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个互相独立但都发生在工作区差异查看器（WorkspaceDiffViewer）中的严重缺陷。

第一个缺陷发生在后端文件变更日志聚合逻辑 `getThreadFileWrites` 中。该逻辑错误地按文件路径对 Write 操作去重，并在写入时清空该路径之前记录的所有 Edit 操作。结果是：当用户在同一线程中对同一路径进行多次 Write/Edit 时，Changes 面板中的操作日志出现不连续，例如先写入、再 Edit、最后覆盖写入，中间那次 Write 会完全消失，只显示第一次 Write 和后面的 Edit。此外，状态门只接受 `done` / `output-available`，导致某些已经执行但持久化状态停留在 `input-available` 的 Write/Edit 被永久排除在变更日志之外。用户看到的是一个被裁剪、不真实、不可信的文件变更历史。

第二个缺陷是前端高亮 Effect 的无限循环。`WorkspaceDiffViewer` 在展开文件时触发同步高亮，但 Effect 依赖项中包含了 `highlightedContents`，同时每次运行都无条件用一个新的 `Map` 调用 `setHighlightedContents`。这形成自触发的无限 Effect 循环，用户只要在 Changes 标签页中展开任意文件，渲染进程就会一直执行高亮/`setState` 循环，导致整个窗口无响应或“硬锁”，只能切换到其他标签页卸载组件才能恢复。

修复的同时还改进了重写（re-Write）的展示方式：同一路径再次写入时不再重复展示完整文件内容，而是携带 `previousContent` 并使用统一 diff 视图渲染 `rewrite` 行。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-28 20:38 | fix(diff-viewer): expanding a file no longer hard-locks the window，修复展开文件时前端高亮 Effect 无限循环导致窗口硬锁 | `8b9c1d33` |
| 2026-08-28 22:16 | fix(changes-panel): keep every Write in the log; render re-Writes as diffs，修复写入/编辑操作日志被错误去重、状态门遗漏以及重写无 diff 展示 | `8aa4a0df` |

> 注：两个 commit 时间顺序为 `8b9c1d33` 在前，`8aa4a0df` 在后。

## 根因分析

### 问题 1: 文件写入/编辑操作日志被按路径错误去重，历史记录不连续

**文件**: `electron/server.ts` (`getThreadFileWrites`)

**问题**：`getThreadFileWrites` 将 Changes 面板的数据源当成了按文件聚合的最终状态，而不是操作日志。代码使用 `fileWritesMap` 按文件路径保存 Write，写入时还会删除该路径之前累积的所有 Edit。最终构建列表时先输出所有 Write，再输出所有 Edit，完全改变了真实的时间顺序。当用户对同一路径做“写入 → 编辑 → 再写入”时，第二次 Write 被去重，第一次 Write 前的 Edit 也被删除，导致中间操作永久消失。

```typescript
// 问题代码
const fileChanges: FileChange[] = [];
// Track latest write for each file (for deduplication in the final list)
const fileWritesMap = new Map<string, FileWriteChange>();
// Track edits per file (keep all edits)
const fileEditsMap = new Map<string, FileEditChange[]>();

// ...

// Write 操作：按路径只保留最新一条
fileWritesMap.set(filePath, writeChange);
// 写入会清空该文件之前的编辑记录
fileEditsMap.delete(filePath);

// Edit 操作：按文件累积
const existingEdits = fileEditsMap.get(filePath) || [];
existingEdits.push(editChange);
fileEditsMap.set(filePath, existingEdits);

// 最终先输出所有 Write，再输出所有 Edit
for (const writeChange of fileWritesMap.values()) {
    fileChanges.push(writeChange);
}
for (const edits of fileEditsMap.values()) {
    fileChanges.push(...edits);
}
```

**修复**：取消 `fileWritesMap` / `fileEditsMap` 的去重逻辑，改为只用一个 `lastWrittenContent` Map 记录每个路径最近一次写入后的内容，用于为重写生成 `previousContent`。每个完成的 Write/Edit 都按其真实时间顺序立即推入 `fileChanges`。Edit 操作还会更新 `lastWrittenContent`，确保后续重写的 diff 基线是编辑后的状态，而不是旧的写入内容。

```typescript
// 修复代码
// The panel is an operation log: every completed Write/Edit appears,
// in chronological order. Do NOT deduplicate writes by path — that
// silently swallowed every re-Write of the same file (and dropped
// the edits that preceded the overwrite), leaving a discontinuous
// history. We only remember the last written content per path so a
// re-Write can be rendered as a diff against it.
const fileChanges: FileChange[] = [];
const lastWrittenContent = new Map<string, string>();

// Write 操作
const previousContent = lastWrittenContent.get(filePath);
if (previousContent !== undefined && previousContent !== content) {
    writeChange.previousContent = previousContent;
}
lastWrittenContent.set(filePath, content);
fileChanges.push(writeChange);

// Edit 操作
fileChanges.push(editChange);

// 跟踪当前内容，让后续 re-Write 以编辑后的状态为 diff 基线
const tracked = lastWrittenContent.get(filePath);
if (tracked !== undefined) {
    lastWrittenContent.set(
        filePath,
        replaceAll ? tracked.split(oldString).join(newString) : tracked.replace(oldString, newString)
    );
}
```

### 问题 2: 工具状态门只接受部分终态，导致已执行的写入/编辑永久不可见

**文件**: `electron/server.ts` (`getThreadFileWrites`)

**问题**：判断 Write/Edit 是否完成时，原始代码只接受 `done` 和 `output-available` 两个状态。但某些工具执行后若错过了 settle-time 的持久化，数据库中该 part 会永远停留在 `input-available`。此时输入已经最终确定，工具实际已经执行，但因为状态名不在白名单中，这些 Write/Edit 会被永久排除在变更日志之外，用户完全看不到已经执行过的文件操作。

```typescript
// 问题代码
// Note: state can be 'done' (non-ACP) or 'output-available' (ACP providers)
const isWriteDone = toolPart.state === 'done' || toolPart.state === 'output-available';

const isEditDone = toolPart.state === 'done' || toolPart.state === 'output-available';
```

**修复**：将 `input-available` 也纳入 Write/Edit 的可用状态。该状态下输入已最终确定，工具已经具备执行条件，不应因为 settle-time 持久化缺失而丢失记录。

```typescript
// 修复代码
// Check if this is a Write tool part with complete input.
// 'done' (non-ACP) / 'output-available' (ACP) are the settled
// states, but 'input-available' also qualifies: the input is
// final and the tool executed — a missed settle-time persist
// must not erase the write from the change log forever.
const isWriteDone =
    toolPart.state === 'done' ||
    toolPart.state === 'output-available' ||
    toolPart.state === 'input-available';

const isEditDone =
    toolPart.state === 'done' ||
    toolPart.state === 'output-available' ||
    toolPart.state === 'input-available';
```

### 问题 3: 同路径重写时 UI 只展示完整文件内容，无法直观反映变更

**文件**: `electron/server.ts`、`src/components/artifacts/git/WorkspaceDiffViewer.tsx`、`src/types/chat.ts`

**问题**：在 `ThreadFileWriteChange` 类型中，Write 操作只有 `content`、`bytesWritten` 等字段，没有“上一次写入内容”的信息。前端 `FileWriteItem` 对每一次 Write 都渲染完整文件内容，且统一显示 `write` 徽标。当用户重写同一路径时，Changes 面板会重复显示完整文件，无法直观看出这次 Write 相对上次究竟改了什么。

```tsx
// 问题代码（前端渲染）
<span className="text-[10px] px-1.5 py-0.5 rounded-sm bg-muted text-muted-foreground shrink-0 font-medium min-w-[38px] text-center">write</span>
<span className="text-xs text-muted-foreground/70 shrink-0">{formatBytes(fileChange.bytesWritten)}</span>

// ...

{/* 展开后直接展示完整内容 */}
{highlightedContent ? (
    <pre className="text-xs p-3 leading-relaxed" dangerouslySetInnerHTML={{ __html: highlightedContent }} />
) : (
    <pre className="text-xs p-3 text-muted-foreground leading-relaxed whitespace-pre-wrap break-all">{fileChange.content}</pre>
)}
```

**修复**：在类型中加入 `previousContent?: string` 字段，后端在检测到同一路径已经存在上次写入内容时，将上次内容写入 `previousContent`。前端抽取统一的 `computeLineDiff` 工具函数，`FileWriteItem` 检测 `previousContent` 后按重写渲染：徽标显示 `rewrite`，统计 `-x / +y` 行数，展开内容为统一的行级 diff，而不再重复展示完整文件。

```tsx
// 修复代码（前端渲染）
const isRewrite = fileChange.previousContent !== undefined;
const diffResult = useMemo(
    () => (isRewrite ? computeLineDiff(fileChange.previousContent!, fileChange.content) : null),
    [isRewrite, fileChange.previousContent, fileChange.content]
);

<span className="...">
    {isRewrite ? 'rewrite' : 'write'}
</span>
{diffResult ? (
    <span className="text-xs text-muted-foreground/70 shrink-0">
        <span className="text-rose-600/70 dark:text-rose-400/70">-{diffResult.removedLines}</span>
        <span className="mx-0.5 text-muted-foreground/50">/</span>
        <span className="text-emerald-600/70 dark:text-emerald-400/70">+{diffResult.addedLines}</span>
    </span>
) : (
    <span className="text-xs text-muted-foreground/70 shrink-0">{formatBytes(fileChange.bytesWritten)}</span>
)}
```

同时后端新增字段：

```typescript
// 修复代码（后端类型）
type: 'write';
filePath: string;
content: string;
/** Content of the previous Write to the same path, when one exists — lets the UI render a rewrite as a diff. */
previousContent?: string;
bytesWritten: number;
toolCallId: string;
messageId: string;
```

### 问题 4: 高亮 Effect 将自身依赖的 Map 放入依赖数组并每次新建 Map，形成无限循环

**文件**: `src/components/artifacts/git/WorkspaceDiffViewer.tsx`

**问题**：`WorkspaceDiffViewer` 的高亮 Effect 依赖了 `highlightedContents`，但 Effect 内部每次运行都会构造一个新的 `Map` 并无条件调用 `setHighlightedContents`。即使某些文件已经高亮过，逻辑仍然会创建一个新的 `Map` 实例，触发组件重渲染，而新 Map 又作为依赖变化再次触发 Effect。用户只要展开任意文件，这个自我重触发循环就会让渲染进程一直执行高亮和 `setState`，造成窗口硬锁。

```typescript
// 问题代码
const highlightExpandedFiles = async () => {
    const newHighlighted = new Map<string, string>();

    for (const key of expandedItems) {
        const change = fileChanges.find(c => getChangeKey(c) === key);
        if (!change) continue;

        const language = getLanguageFromPath(change.filePath);

        if (isWriteChange(change)) {
            // Skip if already highlighted
            if (highlightedContents.has(key)) {
                newHighlighted.set(key, highlightedContents.get(key)!);
                continue;
            }

            try {
                const html = await highlightCode(change.content, language, isDark);
                const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
                if (codeMatch) {
                    newHighlighted.set(key, codeMatch[1]);
                } else {
                    newHighlighted.set(key, change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;'));
                }
            } catch {
                newHighlighted.set(key, change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;'));
            }
        }
        // Edit changes use the diff library directly, no highlighting needed
    }

    setHighlightedContents(newHighlighted);
};

if (expandedItems.size > 0 && fileChanges.length > 0) {
    highlightExpandedFiles();
}
// 依赖数组包含 highlightedContents，且每次运行都 setHighlightedContents(new Map)
}, [expandedItems, fileChanges, isDark, highlightedContents, getChangeKey]);
```

**修复**：使用 `useRef` 维护 `highlightedContents` 的实时镜像，Effect 不再依赖 `highlightedContents` 本身。高亮时先检查 ref 缓存，只对尚未高亮的 key 执行异步高亮，并将结果收集到 `updates` 数组。如果没有任何新增高亮，则直接跳过 `setState`。需要更新状态时使用函数式更新合并到前一个 Map，避免替换整个 Map 导致无意义的新身份。主题切换时显式清空缓存，让旧颜色重新高亮。

```typescript
// 修复代码
// Live mirror so the effect below can read the cache without depending on
// it. The previous version had `highlightedContents` in its deps AND set a
// brand-new Map every run — a self-retriggering infinite effect loop that
// pegged the renderer the moment any file was expanded.
const highlightedContentsRef = useRef(highlightedContents);
highlightedContentsRef.current = highlightedContents;

// Theme flips invalidate the highlighted HTML (colors are baked in).
useEffect(() => {
    setHighlightedContents(new Map());
}, [isDark]);

// Highlight expanded files
useEffect(() => {
    if (expandedItems.size === 0 || fileChanges.length === 0) return;
    let cancelled = false;

    (async () => {
        const updates: Array<[string, string]> = [];
        for (const key of expandedItems) {
            if (highlightedContentsRef.current.has(key)) continue;
            const change = fileChanges.find(c => getChangeKey(c) === key);
            if (!change || !isWriteChange(change)) continue;
            // Edit changes use the diff library directly, no highlighting needed.

            const language = getLanguageFromPath(change.filePath);
            try {
                const html = await highlightCode(change.content, language, isDark);
                const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
                updates.push([
                    key,
                    codeMatch
                        ? codeMatch[1]
                        : change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;')
                ]);
            } catch {
                updates.push([
                    key,
                    change.content.replace(/</g, '&lt;').replace(/>/g, '&gt;')
                ]);
            }
        }

        // Only set state when something actually changed — and merge into
        // the previous map instead of replacing it, so this effect never
        // manufactures a new identity for unchanged content.
        if (cancelled || updates.length === 0) return;
        setHighlightedContents(prev => {
            const next = new Map(prev);
            for (const [k, v] of updates) next.set(k, v);
            return next;
        });
    })();

    return () => {
        cancelled = true;
    };
}, [expandedItems, fileChanges, isDark, getChangeKey]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8b9c1d33` | fix(diff-viewer): expanding a file no longer hard-locks the window — 修复展开文件触发的无限 Effect 循环，窗口不再硬锁 |
| `8aa4a0df` | fix(changes-panel): keep every Write in the log; render re-Writes as diffs — 后端保留所有 Write/Edit 操作日志，支持 `previousContent`，前端将重写渲染为 diff |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作历史不连续** | 高 | 同一文件多次写入或编辑时，部分 Write/Edit 从变更面板消失，用户看到的是被裁剪的操作历史 |
| **已执行操作不可见** | 高 | 若工具 part 状态停留在 `input-available`，已执行的 Write/Edit 可能永久不出现在 Changes 面板 |
| **窗口硬锁/无响应** | 严重 | 用户在 Changes 标签页展开文件时，高亮 Effect 无限循环导致渲染进程无响应，只能切换标签页恢复 |
| **重写展示冗长** | 中 | 同路径重写时重复展示完整文件内容，无法快速判断本次变更范围 |
| **历史可信度下降** | 高 | 操作日志丢失和重排使用户难以判断 AI 实际执行了哪些文件变更，影响信任 |
| **主题切换高亮异常** | 低 | 修复前主题切换后旧高亮缓存未被清理，可能导致代码颜色不符合当前主题 |

## 经验教训

### 1. 操作日志是 append-only 审计记录，禁止按业务主键去重

Changes 面板本质上是一个操作日志，而不是按文件聚合的最终状态视图。按文件路径去重 Write、删除该路径之前的 Edit，会直接破坏历史真实性。后续设计中，任何日志型数据都应保留完整事件序列；需要最终状态或 diff 基线时单独维护派生数据，而不是通过丢弃事件来获得。

**行动项**: 审查其他聚合接口是否存在类似“按主键去重导致操作日志丢失”的模式；为 `getThreadFileWrites` 增加多 Write/Edit 交叉场景测试。

### 2. 异步状态机必须完整枚举所有具备执行语义的状态

工具 part 的状态不可能只依赖理想的 `done` / `output-available` 终态。若持久化时点丢失，`input-available` 可能成为实际已执行操作的最终可观测状态。只枚举“看起来完成”的状态会掩盖真实执行记录。

**行动项**: 为工具 part 状态建立显式状态机文档，列出哪些状态可以安全视为“输入最终且已执行”；在状态判断处使用统一 helper，避免每个调用方各自拼写状态白名单。

### 3. React Effect 中更新自身依赖的状态时，必须使用 ref 和函数式更新

该 bug 是典型的“Effect 依赖中包含自身 setState 构建的对象 + 每次运行都创建新对象”导致的自触发循环。修复方式应为：不在依赖数组中放易变对象/Map，通过 ref 读取缓存，使用函数式 setState 合并更新，并在无变化时完全跳过 setState。

**行动项**: 添加 ESLint / Code Review 规则，重点审核依赖数组中包含 `setState` 生成的 Map/Object 的 Effect；优先使用 `useRef` 镜像和函数式更新。

### 4. 相似渲染逻辑应抽取复用，避免并行实现分叉

`FileEditItem` 本来已经实现了行级 diff，但 `FileWriteItem` 重写场景又在重复实现类似逻辑。此次修复抽取了 `computeLineDiff`，让 Write 的重写视图和 Edit 视图共享同一套 diff 计算。这样既能减少代码分叉，也能统一 `-x / +y` 统计和空 diff 处理。

**行动项**: 对 UI 组件中重复的 diff/highlight 逻辑继续提取公共工具函数，并补充单元测试。

## 预防措施

### 短期

- [ ] 为 `getThreadFileWrites` 增加回归测试：同一路径多次 Write、Write/Edit/Write、`input-available` 状态下 Write/Edit 必须全部出现且顺序正确
- [ ] 为 `WorkspaceDiffViewer` 增加前端回归测试：展开文件后不得产生无限制 DOM mutation / Effect 循环
- [ ] Code Review 重点检查 Effect 依赖中包含 Map/Object 且无条件 setState 的组件
- [ ] 为 `previousContent` 链路增加校验，确保每次 re-Write 的 diff 基线正确

### 长期

- [ ] 建立工具 part 状态机文档，统一状态判定逻辑，避免多处重复枚举状态
- [ ] 引入 React Hooks 静态分析规则，检测“setState 在 Effect 中创建新对象并放入依赖”的反模式
- [ ] 重构变更面板数据模型，明确区分“操作日志”和“文件最终状态/最新内容缓存”，避免用同一个结构承载两种语义
- [ ] 评估使用 React DevTools / CDP 自动监控长时间 Effect 循环和 DOM mutation churn，提前发现此类硬锁问题

## 相关文档

- `electron/server.ts` - 后端 `getThreadFileWrites` 文件变更日志聚合逻辑，修复去重、状态门槛，并新增 `previousContent`
- `src/components/artifacts/git/WorkspaceDiffViewer.tsx` - 前端差异查看器组件，修复高亮 Effect 无限循环，支持重写 diff 展示
- `src/types/chat.ts` - `ThreadFileWriteChange` 类型定义，新增 `previousContent` 可选字段