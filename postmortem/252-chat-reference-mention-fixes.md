# Postmortem: 聊天引用与提及修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-252 |
| **严重级别** | P2 - 中等（功能缺陷，影响 @ 提及管理与文件引用点击交互） |
| **影响范围** | 使用聊天中 @ 提及检查器的用户；点击助手回复中文件引用药丸的用户。在 Windows/macOS 大小写或 Unicode 规范化差异、以及包含 `outputs/`、`builder/`、`about/`、`layout/` 等被误忽略目录的工程中受影响更明显 |
| **发生时间** | 2026-09-17 12:21 ~ 2026-09-17 17:36 |
| **持续时间** | 约 5 小时 15 分钟（修复发布窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两类相互独立但都集中在聊天引用与提及交互上的缺陷：

1. **@ 提及检查器标签状态错乱**：用户在消息草稿中删除 `@` 后，右侧检查器中的标签页可能仍然存在；用户关闭一个仍被草稿 `@` 持有的标签页后，下一次添加任意 `@` 又会导致该标签页复活。发送消息后，被保留的 pinned 标签页仍然无法关闭。根因是标签页状态镜像了 token table，而不是草稿文本；token table 为支持 Cmd+Z 会保留已删除 token，因此 UI 无法判断哪些标签仍被真实草稿持有。

2. **助手回复中的文件引用药丸点击无响应**：行内代码格式的文件名被乐观渲染成链接，但用户点击后经常没有任何反应，侧边栏也不展开。根因包括：文件树缓存未命中时点击静默放弃；文件匹配只做精确大小写后缀匹配；文件监听忽略规则使用子串匹配，误伤了 `outputs/`、`builder/` 等合法目录，导致文件树长期不刷新。

这两类问题都表现为"用户看到可点击或可管理的内容，但操作后状态不符合预期或完全没有反馈"。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-17 12:21 | fix(chat): file-reference pills that did nothing on click — reload on miss, folded match, say "not found" | `bac9b9e8` |
| 2026-09-17 17:36 | fix(mentions): keep a closed tab closed, and mirror the draft text rather than the token table | `40a24689` |

## 根因分析

### 问题 1：`MentionTab` 缺少 `attached` 状态，且协调逻辑镜像 token table 而非草稿文本

**文件**: `src/atoms/references.ts`, `src/lib/mentionInspector.ts`, `src/pages/Chat.tsx`, `src/components/artifacts/MentionInspector.tsx`

**问题**：`MentionTab` 只有 `pinned` 字段。`pinned` 表示"用户主动保留、发送后仍存活"，但无法表示"当前是否被草稿中的 `@` 持有"。这导致两个互相矛盾的交互：

- 用户关闭一个仍被草稿 `@` 持有的标签页后，`reconcileMentionTabs` 看到草稿 token 仍然存在，又把它加回来。
- 用户删除草稿中的 `@` 后，因为 token table 为支持撤销而保留已删除 token，而 `Chat.tsx` 正使用 token table 来更新标签页，所以标签页不会从检查器中移除。

```typescript
// 问题代码：MentionTab 数据模型
export interface MentionTab {
    token: ComposerReferenceToken;
    /** Survives sending, and survives the token being deleted from the draft. */
    pinned: boolean;
}
```

```typescript
// 问题代码：reconcileMentionTabs 只根据 pinned 或 live token 保留标签
export function reconcileMentionTabs(open: MentionTab[], tokens: ComposerReferenceToken[]): MentionTab[] {
    const live = new Map(tokens.map(t => [t.uri, t]));
    const kept = open.filter(tab => tab.pinned || live.has(tab.token.uri));
    const seen = new Set(kept.map(tab => tab.token.uri));
    // New tokens join at the end: newest attached is newest tab, like a browser.
    const added = tokens.filter(t => !seen.has(t.uri)).map(token => ({ token, pinned: false }));
    return [...kept, ...added];
}
```

```typescript
// 问题代码：Chat.tsx 将 token table 作为标签协调来源
const handleReferenceTokensChange = useCallback(
    (tokens: ComposerReferenceToken[]) => {
        setReferenceTokens(tokens);
        // The inspector mirrors the draft, and only the draft: attaching a
        // reference opens its tab, deleting it closes the tab again. The
        // picker's own browsing never reaches here, which is what keeps a
        // tab meaning "this really went in".
        setMentionTabs(prev => reconcileMentionTabs(prev, tokens));
        if (threadId) {
            saveThreadState(threadId, { referenceTokens: tokens });
        }
    },
    [threadId, saveThreadState, setMentionTabs]
);
```

**修复**：为 `MentionTab` 增加 `attached` 字段，明确表示"当前是否被草稿中的 `@` 持有"。协调逻辑改为读取 `tokensInDraft(input, referenceTokens)`，而不是 token table。`tabsAfterSend` 在发送后把保留标签标记为 `attached: false`，使其可以被关闭。`MentionInspector` 只对未被草稿持有的标签显示关闭按钮。

```typescript
// 修复代码：MentionTab 增加 attached
export interface MentionTab {
    token: ComposerReferenceToken;
    /** Survives sending, and survives the token being deleted from the draft. */
    pinned: boolean;
    /**
     * The token is in the draft right now. Such a tab is held open by the
     * draft, not by the user: closing it from the strip would only have the
     * next reconcile open it again, so the strip offers no close for it — the
     * draft's `@` is the thing to delete. It is false for a pinned tab whose
     * token is gone (or was sent), and for a reading tab.
     */
    attached: boolean;
}
```

```typescript
// 修复代码：reconcileMentionTabs 维护 attached，且无变化时返回原数组
export function reconcileMentionTabs(open: MentionTab[], tokens: readonly ComposerReferenceToken[]): MentionTab[] {
    const live = new Map(tokens.map(t => [t.uri, t]));
    // Runs on every draft edit, so an unchanged strip must come back as the
    // same array — a fresh one would re-render the inspector per keystroke.
    const kept = open
        .filter(tab => tab.pinned || live.has(tab.token.uri))
        .map(tab => (tab.attached === live.has(tab.token.uri) ? tab : { ...tab, attached: !tab.attached }));
    const seen = new Set(kept.map(tab => tab.token.uri));
    // New tokens join at the end: newest attached is newest tab, like a browser.
    const added = tokens.filter(t => !seen.has(t.uri)).map(token => ({ token, pinned: false, attached: true }));
    if (added.length === 0 && kept.length === open.length && kept.every((tab, i) => tab === open[i])) return open;
    return [...kept, ...added];
}
```

```typescript
// 修复代码：Chat.tsx 从草稿文本派生 labels，而不是 token table
const handleReferenceTokensChange = useCallback(
    (tokens: ComposerReferenceToken[]) => {
        setReferenceTokens(tokens);
        if (threadId) {
            saveThreadState(threadId, { referenceTokens: tokens });
        }
    },
    [threadId, saveThreadState]
);

// The inspector mirrors the draft, and only the draft: attaching a
// reference opens its tab, deleting its `@` from the text closes the tab
// again. It reads the text, not the token table — the table keeps a
// deleted token so Cmd+Z can restore the badge, and mirroring it used to
// leave a tab open (with no way to close it that stuck) after the user had
// erased the `@`. The picker's own browsing never reaches here, which is
// what keeps a tab meaning "this really went in".
useEffect(() => {
    setMentionTabs(prev => reconcileMentionTabs(prev, tokensInDraft(input, referenceTokens)));
}, [input, referenceTokens, setMentionTabs]);
```

```tsx
// 问题代码：Close 按钮对仍被草稿持有的标签可见
{(tab.pinned || ephemeral?.uri === tab.token.uri) && (
    <button type="button" onClick={() => { ... }}>...</button>
)}
```

```tsx
// 修复代码：只有未被草稿持有的标签才能从检查器关闭
{!tab.attached && (
    <button type="button" onClick={() => { ... }}>...</button>
)}
```

另外，`tabsAfterSend` 也同步修复：

```typescript
// 问题代码
export function tabsAfterSend(tabs: MentionTab[]): MentionTab[] {
    return tabs.filter(tab => tab.pinned);
}
```

```typescript
// 修复代码
export function tabsAfterSend(tabs: MentionTab[]): MentionTab[] {
    // The draft that held them is gone with the send, so nothing is attached.
    return tabs.filter(tab => tab.pinned).map(tab => ({ ...tab, attached: false }));
}
```

---

### 问题 2：文件引用的后缀匹配只做精确大小写，未考虑 Windows/macOS 的路径规格差异

**文件**: `src/lib/fileReference.ts`

**问题**：`resolveFileReference` 只做 `path.endsWith(suffix)` 的精确匹配。Windows 文件系统通常大小写不敏感，macOS 默认也大小写不敏感，并且会将文件名以 NFD 形式存储。助手生成的 `.pdf` 可能与磁盘上的 `.PDF`、`é` 的 NFC/NFD 形式不一致，导致合法文件无法命中，点击时解析结果为 `null`。

```typescript
// 问题代码：只做精确后缀匹配
const suffix = `/${candidate}`;
let match: string | null = null;
for (const p of index.list) {
    if (p.endsWith(suffix)) {
        if (match) return null; // ambiguous
        match = p;
    }
}
return match ? { relPath: match, line } : null;
```

**修复**：引入 `foldPath`，对路径做 NFC 规范化并转为小写；先做精确后缀匹配，失败后再做折叠后的后缀匹配，并返回磁盘上的实际拼写。

```typescript
// 修复代码：增加 folded 索引与 foldPath
interface FileIndex {
    set: Set<string>;
    // Full list, used for unique-suffix matching (bare basename or partial path).
    list: string[];
    // The same list folded through `foldPath`, index-aligned with `list`.
    folded: string[];
}

// Windows and (by default) macOS file systems are case-insensitive, and a name
// typed by the model can differ from the one on disk in case or in Unicode
// normalisation (`é` as one code point vs. e + combining accent — macOS stores
// NFD, the model emits NFC). Both name the same file, so both must match.
function foldPath(p: string): string {
    return p.normalize('NFC').toLowerCase();
}
```

```typescript
// 修复代码：先精确匹配，再折叠匹配
const exact = uniqueSuffix(index.list, `/${candidate}`);
if (exact) return { relPath: exact, line };
// Same again, ignoring case and normalisation form (see foldPath). Only the
// on-disk spelling is handed on: that is the name the server can open.
const foldedAt = uniqueSuffixIndex(index.folded, `/${foldPath(candidate)}`);
return foldedAt === null ? null : { relPath: index.list[foldedAt], line };
```

```typescript
function uniqueSuffixIndex(list: string[], suffix: string): number | null {
    let match: number | null = null;
    for (let i = 0; i < list.length; i++) {
        if (list[i].endsWith(suffix)) {
            if (match !== null) return null; // ambiguous
            match = i;
        }
    }
    return match;
}
```

---

### 问题 3：点击文件引用在缓存未命中时静默失败，且没有刷新机制

**文件**: `src/components/ai-elements/async-code-block.tsx`, `src/contexts/ArtifactWorkspaceContext.tsx`

**问题**：文件引用药丸的渲染门控很宽松：任何形似路径的字符串都会被渲染为可点击链接。但点击处理函数 `resolveFileReferenceLive(text)` 在缓存文件树中找不到文件时直接返回 `null`，然后什么都不做。已完成的助手消息可能持有过期的文件树上下文，不会在 workspace 就绪后重新渲染，于是用户点击后既没有打开文件，也没有任何错误提示。

```typescript
// 问题代码：解析失败就静默返回
const ref = resolveFileReferenceLive(text);
if (!ref) return; // path-shaped but not a real file → do nothing
openWorkspaceFileLive(ref.relPath);
```

**修复**：将调用改为 `openFileReferenceLive`，返回 `'opened' | 'not-found' | 'no-workspace'` 结果；缓存未命中时先重新拉取 workspace 文件树，再解析一次；仍失败则弹出 toast 提示"文件不在当前工作区"。

```typescript
// 修复代码：失败时给出 toast，而不是静默 no-op
void openFileReferenceLive(text).then(outcome => {
    if (outcome === 'not-found') toast.error(i18n.t('chat.fileReference.notFound', { name: text.trim() }));
});
```

同时，`ArtifactWorkspaceContext` 向 `publishWorkspaceFiles` 传入刷新回调，允许点击请求在缓存 miss 时重新拉取磁盘上的文件树，并替换旧缓存。

```typescript
// 问题代码：没有提供缓存 miss 时的刷新回调
useEffect(() => {
    publishWorkspaceFiles(fileTree, workspacePath, relPath => {
        setIsOpen(true);
        setActiveTab('files');
        setExplorerCollapsed(true);
        selectFile(relPath);
    });
}, [fileTree, workspacePath, setIsOpen, setActiveTab, setExplorerCollapsed, selectFile]);
```

```typescript
// 修复代码：传入 async 刷新回调，缓存 miss 时重新取树
useEffect(() => {
    publishWorkspaceFiles(
        fileTree,
        workspacePath,
        relPath => {
            setIsOpen(true);
            setActiveTab('files');
            setExplorerCollapsed(true);
            selectFile(relPath);
        },
        workspaceId
            ? async () => {
                  const data = await workspaceApiClient.getWorkspaceFiles(workspaceId, { showHiddenFiles: showHiddenFilesRef.current });
                  if (globalInitializedWorkspaceId === workspaceId) setFileTree(data.files);
                  return data.files;
              }
            : null
    );
}, [fileTree, workspacePath, workspaceId, setIsOpen, setActiveTab, setExplorerCollapsed, selectFile]);
```

---

### 问题 4：文件监听忽略规则用子串匹配，合法目录变更被误丢弃

**文件**: `electron/fileWatcher.ts`

**问题**：旧版 `shouldIgnore` 使用一组正则表达式，其中很多是裸子串匹配。`/out[/\\]?/` 会匹配到 `outputs/…`，`/build[/\\]?/` 会匹配到 `builder/…`，`/dist[/\\]?/` 会匹配到 `distributor/…` 等。Watcher 因此丢弃这些合法目录下的文件变更，文件树长期不刷新，导致助手的文件引用指向一个树中从未出现过的文件。

```typescript
// 问题代码：子串匹配会误伤包含 ignore 关键字的合法路径
const IGNORED_PATTERNS = [
    /^\./, // dotfiles at root
    /[/\\]\./, // dotfiles in subdirs
    /node_modules/,
    /\.git/,
    /dist[/\\]?/,
    /build[/\\]?/,
    /\.next/,
    /\.nuxt/,
    /\.cache/,
    /\.output/,
    /\.turbo/,
    /\.parcel-cache/,
    /\.vite/,
    /\.svelte-kit/,
    /coverage/,
    /vendor/,
    /__pycache__/,
    /\.pytest_cache/,
    /\.tox/,
    /\.venv/,
    /venv[/\\]?/,
    /\.env/,
    /target[/\\]?/, // Rust/Cargo
    /out[/\\]?/, // Common build output
    /\.idea/,
    /\.vscode/,
];

function shouldIgnore(relativePath: string): boolean {
    return IGNORED_PATTERNS.some(pattern => pattern.test(relativePath));
}
```

**修复**：改为按路径段匹配。只有完整的路径段命中 dotfile/dot-directory 或已知构建目录名时才忽略。这样 `outputs/`、`builder/`、`about/`、`layout/` 等合法目录不再被误判。

```typescript
// 修复代码：按完整路径段匹配，并导出供测试
const IGNORED_DIR_NAMES = new Set([
    'node_modules',
    'dist',
    'build',
    'coverage',
    'vendor',
    '__pycache__',
    'venv',
    'target', // Rust/Cargo
    'out', // Common build output
]);

export function shouldIgnore(relativePath: string): boolean {
    for (const segment of relativePath.split(/[/\\]/)) {
        if (!segment) continue;
        // Dotfiles and dot-directories at any depth: .git, .cache, .next, .env, .venv, .vscode…
        if (segment.startsWith('.'))