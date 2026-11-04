# Postmortem: 个人后台运行无输出仍显示通知气泡问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-330 |
| **严重级别** | P2 - 中等（用户体验缺陷，不涉及数据安全或核心功能崩溃） |
| **影响范围** | 所有使用个人后台运行（dispatch、routine、herdr follow-up）的桌面端与 iOS 用户；历史上已写入数据库的无输出通知气泡 |
| **发生时间** | 2026-11-04 |
| **持续时间** | 约 21 秒（修复提交作者时间 2026-11-04 22:26:09 ~ 22:26:30；用户可见问题实际存在更久） |
| **修复 Commits** | 3 个 |

## 事故描述

个人后台运行（personal background run）在成功但没有可向用户报告的内容时，仍然会以聊天消息的形式发出通知气泡。典型表现为：

1. 后台运行完成后，聊天线程中出现 `(no output)`、`（无输出）`、`(无输出)` 等无意义气泡。
2. 某些 dispatch 任务在没有任何实际文本结果时，会产生 `「标题」弄好了。` 或 `"Title" is done.` 之类的占位气泡。
3. 主会话 routine 仅使用工具、没有文本输出时，会被误判为失败并产生错误报告。
4. 桌面端、iOS 端都没有识别并渲染层隐藏这些“无输出”气泡；这些气泡还会被 iOS 时间戳分组逻辑当作有效消息，影响会话时间分隔显示。
5. 数据库中已经积累了大量此类历史消息。这些消息可能作为其他消息的父节点，直接删除会导致消息父子链断裂；`chat_threads.metadata.activePath` 中也可能引用已删除的 id。

该问题属于体验层缺陷：用户会在个人聊天中看到明显无意义的气泡，产生“任务完成但没有任何内容”的困惑，并可能被误导认为某些例行任务失败。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 22:26:09 | 修复后台运行成功且无可说内容时仍发帖的问题 | `76691547` |
| 2026-11-04 22:26:29 | 新增数据库一次性清理历史无输出通知气泡 | `29d929b7` |
| 2026-11-04 22:26:30 | 修复桌面端与 iOS 渲染层永不显示无输出通知气泡 | `11764307` |

## 根因分析

### 问题 1: 前端渲染层没有识别并隐藏“无输出”通知气泡

**文件**: `src/components/ChatMessageCard.tsx`, `ios-native/Alma/Chat/MessageRow.swift`

**问题**：桌面端和 iOS 将所有 assistant 消息都当成普通消息渲染。后端已经会发送 `(no output)` / `（无输出）` 通知，但前端既没有识别这些哨兵文本，也没有将其与普通业务回复区分开。用户因此会看到内容几乎为空、却占用完整消息卡片的气泡。

```tsx
// 问题代码 - 旧 ChatMessageCard 直接进入完整渲染
export const ChatMessageCard = memo(function ChatMessageCard({
    threadId,
    threadModel,
    enableArtifacts,
    // ... 大量 props
}: ChatMessageProps) {
    // 没有 isNoOutputNotice 早退，所有消息都渲染
});
```

```swift
// 问题代码 - iOS 只按 stamped 分支渲染，没有过滤无输出通知
var body: some View {
    if stamped {
        VStack(spacing: Theme.Spacing.messageGap) {
            PersonalStamp(date: message.createdAt)
            row
        }
    } else {
        row
    }
}
```

**修复**：新增统一的 `isNoOutputNotice` 判定。桌面端在渲染入口直接返回 `null`，消息仍保留在线程状态中，但视觉上完全隐藏；iOS 也在 `MessageRow` 中返回 `EmptyView()`。

```tsx
// 修复代码 - 桌面端渲染入口先过滤无输出通知
export const ChatMessageCard = memo(function ChatMessageCard(props: ChatMessageProps) {
    if (isNoOutputNotice(props.message.message, props.message.metadata as Record<string, unknown> | undefined)) return null;
    return <ChatMessageCardBody {...props} />;
});
```

```swift
// 修复代码 - iOS 对无输出通知直接显示空视图
var body: some View {
    if message.isNoOutputNotice {
        // A background run's "（无输出）" says nothing: show nothing.
        EmptyView()
    } else if stamped {
        VStack(spacing: Theme.Spacing.messageGap) {
            PersonalStamp(date: message.createdAt)
            row
        }
    } else {
        row
    }
}
```

iOS 侧新增了多语言哨兵识别：

```swift
extension ChatMessage {
    var isNoOutputNotice: Bool {
        guard isPostedWhole, !parts.isEmpty, parts.allSatisfy({ $0.kind == .text }) else { return false }
        return Self.isNoOutputSentinel(parts.map(\.text).joined(separator: "\n"))
    }

    static func isNoOutputSentinel(_ raw: String) -> Bool {
        let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return false }
        let bare = #"^[\s"'`*_“”「」『』]*"# + noOutputWords + #"[\s"'`*_“”「」『』。.]*$"#
        func matches(_ s: String, _ p: String) -> Bool { s.range(of: p, options: [.regularExpression, .caseInsensitive]) != nil }
        let tail = #"[(（]\s*"# + noOutputWords + #"\s*[)）][\s"'`*_“”「」『』。.]*$"#
        return matches(t, bare) || matches(t, tail)
    }

    private static let noOutputWords = "(?:no output|nothing to report|无输出|無輸出|没有输出|沒有輸出|无内容|出力なし)"
}
```

### 问题 2: 无输出判定只识别英文 `(no output)`，且成功空结果会降级为占位气泡

**文件**: `electron/personal/personalAgent.ts`, `electron/services/cronService.ts`

**问题**：后台运行“是否无输出”的判断逻辑曾被分散在 `cronService.ts` 和 `personalAgent.ts` 中，而且只匹配英文 `(no output)`。中文 `（无输出）`、`(无输出)`、带 Markdown 包装的 `**(no output)**`、纯空格等都不会被识别。结果是这些本应静默的成功运行仍会触发通知。此外，当 `summary` 为空时，通知逻辑会退回 `「标题」弄好了。` 这类占位文案。

```typescript
// 问题代码 - 仅识别英文 (no output)
export function isQuietRunReply(text: string): boolean {
    const t = text.trim();
    // "(no output)" on its own last line still means silence, even after a stray preamble.
    return !t || t === '(no output)' || /(^|\n)\s*\(no output\)\s*$/.test(t) || isHeartbeatOkText(t);
}
```

```typescript
// 问题代码 - dispatch 空结果不会被视为“无事可说”
const nothing = (result ?? '').trim() === '(no output)' || !!error?.startsWith('[Delivery Skipped]');
```

```typescript
// 问题代码 - 文本为空或哨兵文本未被识别时，会生成占位气泡
if ((text ?? '').trim() === '(no output)') {
    this.finishRun(run, 'done', 'Nothing to report', undefined, false);
    return;
}
```

```typescript
// 问题代码 - 空摘要会降级为 “「标题」弄好了。” 占位文案
: summary || (zh ? `「${run.title}」弄好了。` : `“${run.title}” is done.`);
```

**修复**：将 `isQuietRunReply` 抽离到 `heartbeatReply.ts`，统一覆盖空文本、多语言无输出哨兵、Markdown 包装等。所有后台运行完成路径都使用同一个规则；成功但无文本时不再发帖，失败仍会发送错误报告。

```typescript
// 修复代码 - 统一使用 heartbeatReply 的 isQuietRunReply
const nothing = isQuietRunReply(result) || !!error?.startsWith('[Delivery Skipped]');
```

```typescript
// 修复代码 - 成功但无文本/哨兵文本都静默
const text = data.assistantMessageId ? host.messageText(data.assistantMessageId) : null;
if (isQuietRunReply(text)) {
    this.finishRun(run, 'done', 'Nothing to report', undefined, false);
    return;
}
```

```typescript
// 修复代码 - 成功且无内容时直接返回，不生成占位气泡
if (!report || !this.settings().reportResults || !this.mainThreadId()) return;
// A success with nothing to say posts nothing: no placeholder bubble.
// A failure always speaks, so the user can see why.
if (status !== 'failed' && isQuietRunReply(summary)) return;
```

```typescript
// 修复代码 - 失败才使用错误文案；成功必然有真实 summary
: summary!;
```

### 问题 3: iOS 时间戳分组把无输出气泡当成有效时间锚点

**文件**: `ios-native/Alma/Personal/PersonalChatStyle.swift`

**问题**：`PersonalStamp.stamped(_:)` 使用消息创建时间计算是否插入 30 分钟时间分割线。无输出通知气泡也是普通消息，会被计入时间锚点。这可能导致真实的用户消息不再显示期望的时间戳，或者时间分割线被错误地推到无意义气泡附近。

```swift
// 问题代码 - 无输出通知也参与时间戳分组
for m in messages where m.role != .system && !m.metadata.isCompactionSummary {
    if last.map({ m.createdAt.timeIntervalSince($0) > 30 * 60 }) ?? true { out.insert(m.id) }
    last = m.createdAt
}
```

**修复**：在时间戳分组计算中，与视觉渲染保持一致，排除无输出通知气泡。

```swift
// 修复代码 - 排除无输出通知
for m in messages where m.role != .system && !m.metadata.isCompactionSummary && !m.isNoOutputNotice {
    if last.map({ m.createdAt.timeIntervalSince($0) > 30 * 60 }) ?? true { out.insert(m.id) }
    last = m.createdAt
}
```

### 问题 4: 历史数据库中的无输出气泡未被清理，简单删除会破坏父子链和 activePath

**文件**: `electron/database-sqlite.ts`, `electron/personal/noOutputCleanup.ts`, `electron/personal/noOutputCleanup.test.ts`

**问题**：此前没有针对历史无输出通知气泡的清理迁移。数据库中已经存在大量此类消息。它们不仅有视觉噪音问题，还可能成为其他消息的父节点；如果直接 `DELETE`，其子消息会变成孤儿节点，`chat_threads.metadata.activePath` 也会指向不存在的消息 id。因此不能只靠前端隐藏，必须进行结构化清理。

**修复**：新增一次性迁移 `remove_no_output_notices_v1`，在 SQLite 初始化时执行：

```typescript
// 修复代码 - DatabaseService 注册迁移
this.migrateRemoveNoOutputNotices();
```

```typescript
private migrateRemoveNoOutputNotices(): void {
    if (!this.sqlite) return;
    const MIGRATION_NAME = 'remove_no_output_notices_v1';
    if (this.hasMigrationRun(MIGRATION_NAME)) return;
    try {
        const { removed, threads } = removeNoOutputNotices(this.sqlite, id => {
            this.deleteFtsForMessage(id);
            this.deleteReferenceLinksForMessage(id);
        });
        if (removed > 0) console.log(`Removed ${removed} empty "(no output)" notice(s) from ${threads} thread(s)`);
        this.markMigrationComplete(MIGRATION_NAME);
    } catch (error) {
        console.error('Error removing no-output notices:', error);
    }
}
```

清理核心逻辑会对每个线程在一个事务内完成重挂父子链、删除通知、过滤 activePath：

```typescript
export function removeNoOutputNotices(db: CleanupDb, onRemoved: (messageId: string) => void = () => {}): { removed: number; threads: number } {
    const rows = db
        .prepare(
            "SELECT id, thread_id, parent_id, message, metadata FROM chat_messages WHERE json_extract(metadata, '$.personal') IS NOT NULL AND length(message) < 4000"
        )
        .all() as { id: string; thread_id: string; parent_id: string | null; message: string; metadata: string | null }[];
    // ...
    const keptParent = (id: string | null): string | null => {
        let cur = id;
        while (cur && ids.has(cur)) cur = parentOf.get(cur) ?? null;
        return cur;
    };
    db.exec('BEGIN');
    try {
        for (const n of notices) {
            reparent.run(keptParent(n.parentId), n.id);
            remove.run(n.id);
        }
        // ...
        if (meta && Array.isArray(meta.activePath)) {
            meta.activePath = (meta.activePath as unknown[]).filter(id => typeof id !== 'string' || !ids.has(id));
            setThread.run(JSON.stringify(meta), threadId);
        }
        db.exec('COMMIT');
    } catch (err) {
        db.exec('ROLLBACK');
        throw err;
    }
    for (const n of notices) onRemoved(n.id);
    // ...
}
```

该迁移还通过回调删除 FTS 索引和引用链接，避免派生数据残留。

## 复现步骤

1. 打开应用，进入个人后台运行相关功能。
2. 创建一个 dispatch、routine 或 herdr follow-up 任务。
3. 任务成功结束，但模型没有产生任何文本结果，或只产生了 `(no output)` / `（无输出）` 等哨兵文本。
4. 查看聊天线程：会看到无输出通知气泡，或 `「标题」弄好了。` 占位气泡。
5. 在 iOS 端观察时间戳：无输出气泡可能成为一个新的时间分隔锚点。
6. 迁移前检查数据库：`chat_messages` 中存在大量 personal 无输出通知行；`chat_threads.metadata.activePath` 仍引用这些消息 id。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始实现 | 后端只在文本完全等于英文 `(no output)` 时抑制通知；中文、日文、Markdown 包装等变体未覆盖 |
| 初始实现 | 前端 `ChatMessageCard` / `MessageRow` 没有识别并隐藏无输出通知气泡 |
| 初始实现 | 成功且无内容时仍生成 `「标题」弄好了。` 占位气泡 |
| 初始实现 | 历史无输出气泡作为普通消息存储，缺少关系安全清理迁移 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `76691547` | 后台运行成功且无可说内容时不再发帖；成功仅使用工具的 routine 视为静默成功，失败仍发送错误 |
| `29d929b7` | 一次性清理历史无输出通知气泡，重建父子链、过滤 activePath、清理 FTS 和引用链接 |
| `11764307` | 桌面端与 iOS 渲染层永不显示无输出通知气泡，并从时间戳分组中排除 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **界面噪音** | 中 | 聊天线程中出现 `(no output)`、`（无输出）` 等无意义气泡 |
| **错误提示** | 中 | 成功空结果后退化为 `「标题」弄好了。`，让用户误以为存在实质结果 |
| **任务状态误解** | 中 | 主会话 routine 仅使用工具时可能被误判为失败 |
| **时间分组异常** | 低 | 无输出气泡被当作 30 分钟时间戳锚点，影响阅读节奏 |
| **历史数据垃圾** | 低 | SQLite 中积累无效 personal 消息，并可能形成脆弱父子链 |
| **数据一致性风险** | 中 | 若直接删除这些消息，会破坏 `parent_id` 和 `activePath` |

## 经验教训

### 1. 静默成功应从源头消除，而不是只靠 UI 隐藏

只在前端隐藏无输出气泡，虽能改善视觉体验，但不会减少数据库垃圾，也不会修复已存在的错误通知生成逻辑。必须优先在后台运行结果处理层判断“无可说内容”，并从不生成通知。

**行动项**: 将“安静成功”作为 PersonalAgent 运行状态机的显式结果处理，在发帖前完成空文本/工具只有输出的判定。

### 2. 跨语言哨兵文本必须集中管理，避免不同客户端各自实现正则

本次问题之前，`cronService` 有自己的 `isQuietRunReply`，只识别英文 `(no output)`；iOS 又有自己的 `isNoOutputSentinel`。同类判定分散必然导致不一致，且新语言变体一出现就会漏判。

**行动项**: 将“无输出哨兵”判定作为跨平台共享规则，前端使用 `src/lib/noOutputReply.ts`，后端使用 `heartbeatReply.ts`，并添加多语言单元测试。

### 3. 数据清理不能只删除行，还要重建关系链和派生索引

对于聊天消息这类具备 `parent_id` 和 `activePath` 的关系型结构，删除一条中间节点会破坏整条链。清理迁移必须在事务内重挂子节点，并清理 FTS、引用链接等派生数据。

**行动项**: 建立“消息删除迁移”模板：每个线程事务、子节点重挂、activePath 过滤、派生索引回调、重复执行幂等测试。

### 4. 视觉隐藏不应影响时间戳、分组等派生 UI 状态

前端隐藏某条消息后，如果其他 UI 逻辑仍遍历原始消息集合，就会出现时间戳消失或错位。视觉过滤和统计分组必须使用同一份消息过滤规则。

**行动项**: 对所有“视觉隐藏、逻辑保留”的消息类型，提供统一的 `visibleMessages` 选择器，让渲染和时间戳分组共享。

## 预防措施

### 短期

- [ ] 为 `isNoOutputNotice` / `isQuietRunReply` 添加覆盖中文、英文、日文、Markdown 包装、空白文本、括号结尾的集成测试。
- [ ] 添加 dispatch、routine、herdr follow-up 的空结果、仅工具调用、失败、正常文本四条路径测试。
- [ ] 在 SQLite 迁移测试中验证父子链、`activePath`、FTS 和引用链接均正确清理。
- [ ] 在桌面端与 iOS 验证隐藏无输出气泡后，时间戳分隔行为仍正确。

### 长期

- [ ] 后台运行结果处理采用统一的 `QuietSuccess` / `Failure` / `Reportable` 状态，而不是在通知层拼装占位文案。
- [ ] 将 shared sentinel 判定模块化，前后端复用同一套规则，避免每个平台重复实现正则。
- [ ] 建立消息“视觉隐藏”与“逻辑删除”规范：视觉隐藏不改变消息状态；删除迁移必须重建关系链和派生索引。
- [ ] 定期审计数据库中 personal 消息，发现新类型的无输出通知时及时沉淀为哨兵规则。

## 相关文档

- `src/components/ChatMessageCard.tsx` - 桌面端聊天卡片渲染入口，添加无输出气泡过滤
- `src/lib/noOutputReply.ts` - 无输出通知共享判定库
- `ios-native/Alma/Chat/MessageRow.swift` - iOS 消息行渲染，添加 `isNoOutputNotice` 判定
- `ios-native/Alma/Personal/PersonalChatStyle.swift` - iOS 时间戳分组，排除无输出气泡
- `electron/database-sqlite.ts` - SQLite 服务，注册 `remove_no_output_notices_v1` 迁移
- `electron/personal/noOutputCleanup.ts` - 历史无输出通知清理实现，包含父子链重建与 activePath 过滤
- `electron/personal/noOutputCleanup.test.ts` - 清理迁移测试
- `electron/personal/personalAgent.ts` - 个人代理运行完成/失败通知逻辑
- `electron/personal/personalAgent.test.ts` - 个人代理无输出、失败、成功场景测试
- `electron/services/cronService.ts` - 例行任务交付抑制逻辑
- `electron/services/cronService.test.ts` - 例行任务静默成功/失败测试
- `electron/services/heartbeatReply.ts` - `isQuietRunReply` 集中实现（从 `cronService` 抽离）