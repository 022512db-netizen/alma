# Postmortem: Compacting 条在错过 context_compacted 后不再挂起

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-337 |
| **严重级别** | P1 - 高（移动端核心会话状态显示错误，无数据丢失/安全问题） |
| **影响范围** | 所有在 Context Compaction 期间 Socket 断开（应用退后台、锁屏、网络切换）的 iOS / Android 用户 |
| **发生时间** | 2026-11-06 ~ 2026-11-06 |
| **持续时间** | 约 0 小时（iOS 与 Android 两平台于同一批次完成修复） |
| **修复 Commits** | 2 个 |

## 事故描述

移动端聊天页会显示一条 “Compacting the conversation…” 状态条（Compacting strip），用于提示用户当前会话正在进行上下文压缩。该状态条原本完全依赖两个一次性 Socket 事件来启停：

- `context_compaction_started`：开始压缩，显示状态条
- `context_compacted`：压缩完成，收起状态条

但在移动端场景中，应用退到后台、锁屏或发生网络切换时，Socket 很容易被系统断开。此时如果服务端正在广播 `context_compacted`，该事件会永久丢失，因为服务端不会为重连客户端重放历史的一次性事件。

结果是：会话压缩实际上已经完成，但客户端仍一直显示 “Compacting the conversation…”。用户会误认为压缩仍在进行，直到重新打开会话或重启应用才可能恢复。该缺陷同时存在于 iOS 和 Android 两端。

本次修复引入了两种补偿信号：

1. 服务端重连时的 `generating_snapshot` 中的 `compacting` 字段；
2. 压缩完成后产生的新 compaction divider 消息。

客户端不再只等待 `context_compacted`，而是会主动用服务器快照和消息变化“治愈”挂起的状态条。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-06 16:55:08 +0800 | iOS 修复：错过 `context_compacted` 后 Compacting strip 不再挂起 | `e95f3c6c` |
| 2026-11-06 16:55:08 +0800 | Android 修复：错过 `context_compacted` 后 Compacting strip 不再挂起 | `fea2eb17` |

## 根因分析

### 核心问题：一次性事件驱动状态 + 断线重连无对账机制

“Compacting the conversation…” 状态条的启停原本只有一条脆弱路径：

```
context_compaction_started  -->  显示状态条
context_compacted           -->  隐藏状态条
```

这条路径没有任何服务端状态对账或本地消息变化检测。一旦 `context_compacted` 因为 Socket 断开而丢失，状态条就陷入永久挂起。

服务端其实在重连时会通过 `generating_snapshot` 下发 `compacting` 列表，表示哪些会话仍在压缩。但旧客户端完全没有消费这个字段。同时，压缩完成会产生一条新的 compaction indicator 消息，旧客户端也没有根据这条消息判断压缩已结束。

---

### 问题 1：`generating_snapshot` 的 `compacting` 字段未被打开会话消费

**文件**:

- `ios-native/Alma/App/AppModel.swift`
- `android-native/app/src/main/java/me/yetone/alma/app/AppModel.kt`

**问题**：服务端重连时会下发 `generating_snapshot`，其中既包含 `ids`（正在生成的线程），也包含 `compacting`（正在压缩的线程）。旧代码只处理了 `ids`，用于更新消息生成状态；对于 `compacting` 字段则完全忽略。打开的 `ThreadModel` 因此失去了一个重要的对账机会。

iOS 修复前：

```swift
case "generating_snapshot":
    generatingIds = Set(e.data["ids"]?.array?.compactMap(\.string) ?? [])
    for i in threads.indices { threads[i].isGenerating = generatingIds.contains(threads[i].id) }
    // compacting 字段被忽略
```

iOS 修复后：

```swift
case "generating_snapshot":
    generatingIds = Set(e.data["ids"]?.array?.compactMap(\.string) ?? [])
    for i in threads.indices { threads[i].isGenerating = generatingIds.contains(threads[i].id) }
    for m in openThreadModels() { m.applyGeneratingSnapshot(e.data) }
```

Android 修复前：

```kotlin
"generating_snapshot" -> {
    generatingIds = e.data["ids"]?.array?.mapNotNull { it.string }?.toSet() ?: emptySet()
    threads = threads.map { it.copy(isGenerating = it.id in generatingIds) }
}
```

Android 修复后：

```kotlin
"generating_snapshot" -> {
    generatingIds = e.data["ids"]?.array?.mapNotNull { it.string }?.toSet() ?: emptySet()
    threads = threads.map { it.copy(isGenerating = it.id in generatingIds) }
    for (m in openThreadModels()) m.applyGeneratingSnapshot(e.data)
}
```

这样，每个已打开的 `ThreadModel` 都能根据 `generating_snapshot.compacting` 判断自己当前是否仍处于压缩状态：

- 如果服务端快照说该线程仍在压缩，但本地没有运行中的 compaction，则启动状态条。
- 如果服务端快照说该线程已经空闲，但本地仍显示压缩中，则立即清理状态条。

---

### 问题 2：`ThreadModel` 没有记录压缩开始时的消息基线

**文件**:

- `ios-native/Alma/Chat/ThreadModel.swift`
- `android-native/app/src/main/java/me/yetone/alma/chat/ThreadModel.kt`

**问题**：如果要通过“新到达的 compaction divider 消息”来推测压缩已结束，就必须知道哪些 divider 在压缩开始时已经存在。旧 `ThreadModel` 没有保存这个基线，因此即使收到了新的 compaction divider，也无法判断它是否是本次压缩产生的。

iOS 修复前：

```swift
private(set) var compaction: Compaction?
private var compactionClear: Task<Void, Never>?
```

iOS 修复后：

```swift
private(set) var compaction: Compaction?
private var compactionClear: Task<Void, Never>?
/// Dividers in view when the running compaction began; see `CompactionHeal`.
private var compactionBaseline: Set<String>?
```

Android 修复前：

```kotlin
var compaction by mutableStateOf<Compaction?>(null); private set
private var compactionClear: Job? = null
```

Android 修复后：

```kotlin
var compaction by mutableStateOf<Compaction?>(null); private set
private var compactionClear: Job? = null
/** Dividers in view when the running compaction began; see [CompactionHeal]. */
private var compactionBaseline: Set<String>? = null
```

同时在设置 compaction 状态时，引入基线记录逻辑。

iOS `setCompaction` 修复前：

```swift
private func setCompaction(_ c: Compaction?) {
    compaction = c
    compactionClear?.cancel()
    guard c != nil, c != .running else { return }
    ...
}
```

iOS `setCompaction` 修复后：

```swift
private func setCompaction(_ c: Compaction?) {
    if c == .running {
        if compaction != .running { compactionBaseline = loaded ? CompactionHeal.indicatorIds(messages) : nil }
    } else {
        compactionBaseline = nil
    }
    compaction = c
    compactionClear?.cancel()
    guard c != nil, c != .running else { return }
    ...
}
```

Android `updateCompaction` 修复前：

```kotlin
private fun updateCompaction(c: Compaction?) {
    compaction = c
    compactionClear?.cancel()
    if (c == null || c == Compaction.Running) return
    ...
}
```

Android `updateCompaction` 修复后：

```kotlin
private fun updateCompaction(c: Compaction?) {
    if (c == Compaction.Running) {
        if (compaction != Compaction.Running) compactionBaseline = if (loaded) CompactionHeal.indicatorIds(messages) else null
    } else {
        compactionBaseline = null
    }
    compaction = c
    compactionClear?.cancel()
    if (c == null || c == Compaction.Running) return
    ...
}
```

注意：如果当前线程尚未加载（`loaded == false`），则基线设为 `nil`。后续自愈逻辑会把 `nil` 基线视为“无证据”，避免把旧的 divider 误判为本次压缩完成的信号。

---

### 问题 3：新到达的 compaction divider 未被识别为压缩完成信号

**文件**:

- `ios-native/Alma/Chat/ThreadModel.swift`
- `ios-native/Alma/Chat/CompactionHeal.swift`
- `android-native/app/src/main/java/me/yetone/alma/chat/ThreadModel.kt`
- `android-native/app/src/main/java/me/yetone/alma/chat/CompactionHeal.kt`

**问题**：压缩完成会产生一条新的 compaction indicator 消息。旧代码在 `handle(_:)` / `load()` 中应用完事件或消息后，只做了常规状态更新，没有检查新出现的 compaction divider 是否意味着压缩已结束。

iOS 修复前，事件处理流程：

```swift
func handle(_ e: ThreadEvent) {
    apply(e)
    trace(e)
}
```

iOS 修复后：

```swift
func handle(_ e: ThreadEvent) {
    apply(e)
    healCompaction()
    trace(e)
}
```

Android 修复前：

```kotlin
fun handle(e: ThreadEvent) {
    apply(e)
    trace(e)
}
```

Android 修复后：

```kotlin
fun handle(e: ThreadEvent) {
    apply(e)
    healCompaction()
    trace(e)
}
```

同时，在会话加载完成、消息合并后也增加了自愈检查。

iOS `load()` 修复前：

```swift
for m in merged where accumulators[m.id] != nil {
    accumulators[m.id]?.reconcile(snapshot: m, authoritative: true)
}
Log.chat.info("fetch \(self.threadId) ok: ...")
```

iOS `load()` 修复后：

```swift
for m in merged where accumulators[m.id] != nil {
    accumulators[m.id]?.reconcile(snapshot: m, authoritative: true)
}
healCompaction()
Log.chat.info("fetch \(self.threadId) ok: ...")
```

自愈核心逻辑新增在 `CompactionHeal` 中：

iOS `CompactionHeal.swift`：

```swift
enum CompactionHeal {
    /// The dividers already in the thread, taken when a compaction starts.
    static func indicatorIds(_ messages: [ChatMessage]) -> Set<String> {
        Set(messages.lazy.filter(\.metadata.isCompactionIndicator).map(\.id))
    }

    /// The divider a compaction that began with `baseline` in view has since
    /// produced, or nil. No baseline (the thread was not loaded yet) proves
    /// nothing: an old divider would look new.
    static func finishedBy(baseline: Set<String>?, messages: [ChatMessage]) -> ChatMessage? {
        guard let baseline else { return nil }
        return messages.last { $0.metadata.isCompactionIndicator && !baseline.contains($0.id) }
    }

    static func savedTokens(_ indicator: ChatMessage) -> Int {
        guard let o = indicator.metadata.originalTokens, let c = indicator.metadata.compactedTokens else { return 0 }
        return max(o - c, 0)
    }

    /// Whether a `generating_snapshot` says `threadId` is compacting. Nil
    /// when the server predates the `compacting` field: then it says nothing.
    static func snapshotSaysCompacting(_ data: JSONValue, threadId: String) -> Bool? {
        guard let ids = data["compacting"]?.array else { return nil }
        return ids.contains { $0.string == threadId }
    }
}
```

Android `CompactionHeal.kt` 为同一逻辑的 Kotlin 实现。

`healCompaction()` 的行为是：

```swift
private func healCompaction() {
    guard compaction == .running,
          let done = CompactionHeal.finishedBy(baseline: compactionBaseline, messages: messages) else { return }
    Log.chat.info("compaction \(self.threadId): divider \(done.id) arrived without context_compacted; clearing")
    setCompaction(.done(savedTokens: CompactionHeal.savedTokens(done)))
}
```

即：如果当前状态是压缩中，并且发现了一条不在基线中的 compaction divider，就认为压缩已经完成，清理状态条，并恢复节省 token 数。

---

### 问题 4：`generating_snapshot` 直接对账，避免状态条无谓启停

**文件**: `ios-native/Alma/Chat/ThreadModel.swift`

**问题**：仅有新 divider 检测仍不够充分。如果重连后服务端已经明确说某个线程不再压缩，客户端必须立即清理状态条，而不必等到新 divider 出现。同理，如果服务端说某个线程仍在压缩，客户端也不能因为错过了 `context_compaction_started` 就完全不知道压缩正在进行。

修复新增了：

```swift
func applyGeneratingSnapshot(_ data: JSONValue) {
    guard let compacting = CompactionHeal.snapshotSaysCompacting(data, threadId: threadId) else { return }
    if compacting {
        if compaction != .running { setCompaction(.running) }
    } else if compaction == .running {
        Log.chat.info("compaction \(self.threadId): snapshot says idle; clearing")
        setCompaction(nil)
    }
}
```

`snapshotSaysCompacting` 返回 `nil` 表示服务端版本较老、没有 `compacting` 字段，此时不改变现有状态，避免误清。

---

## 复现步骤

1. 在 iOS 或 Android 客户端中打开一个长对话，触发上下文压缩。
2. 当页面显示 “Compacting the conversation…” 时，将应用切到后台或锁屏，使 Socket 断开。
3. 服务端继续完成压缩，并广播 `context_compacted`。
4. 客户端因为 Socket 断开未收到该事件。
5. 重新回到应用，Socket 重连，收到 `generating_snapshot`。
6. 打开原会话，观察 Compacting strip 是否仍挂起。

修复前：状态条会一直显示，直到重新打开会话或重启应用。

修复后：状态条会被以下任一信号正确清理：

- 服务端重连快照中 `compacting` 列表不包含该线程；
- 该线程加载或实时事件中出现了新的 compaction divider；
- 服务端快照明确显示该线程仍在压缩，则状态条保持一致，不会错误消失。

## 修复方案

### 1. 消费服务端 connect-time 快照

将 `generating_snapshot` 的 `compacting` 字段传递给所有打开的 `ThreadModel`，用于状态对账。

### 2. 记录 compaction 开始时的 divider 基线

当 compaction 进入 running 状态时，记录当前消息中已有的 compaction indicator 集合。若线程尚未加载，基线记为 `nil`，后续不做基于 basline 的新 divider 判断。

### 3. 新增 CompactionHeal 自愈逻辑

通过 `healCompaction()` 在每次事件应用和消息加载后检查：

- 当前是否仍为 running；
- 是否存在不在基线中的新 compaction divider；
- 如果存在，则压缩已结束，清理状态条。

### 4. 增加单元测试

两端均新增测试：

- `testReconnectSnapshotWithoutTheThreadClearsTheStrip`
- `testReconnectSnapshotStillCompactingKeepsTheStrip`
- `testOlderServerSnapshotSaysNothing`
- `testSnapshotStartsTheStripForACompactionSeenOnlyThere`
- `testANewDividerEndsTheCompaction`
- `noBaselineProvesNothing`
- `snapshotCompactingField`
- `savedTokensNeverNegativeOrMissing`

这些测试覆盖了错过 `context_compacted` 后最常见的恢复场景。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e95f3c6c` | fix(ios): the Compacting strip no longer hangs after a missed context_compacted |
| `fea2eb17` | fix(android): the Compacting strip no longer hangs after a missed context_compacted |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **UI 状态挂起** | 高 | Compacting strip 在压缩完成后仍长时间显示 |
| **用户困惑** | 中 | 用户误以为会话仍在压缩，可能不敢继续发送消息 |
| **恢复路径不直观** | 中 | 用户需重新打开会话或重启应用才能恢复 |
| **数据丢失** | 无 | 压缩本身由服务端完成，未发现消息或内容丢失 |
| **安全风险** | 无 | 不涉及跨线程数据泄漏或权限错位 |

## 经验教训

### 1. 不要用一次性事件作为状态清理的唯一手段

一次性 Socket 事件在移动端并不可靠。应用退后台、锁屏、弱网、系统省电策略都可能导致 Socket 断开和事件丢失。对于需要可靠启停的 UI 状态，必须提供至少一种基于服务端快照或本地数据变化的对账机制。

**行动项**：审查所有由一次性 Socket 事件驱动的 UI 状态，评估是否存在断线丢事件导致永久挂起的风险。

### 2. 服务端已经下发的快照字段必须完整消费

`generating_snapshot` 中已经存在 `compacting` 字段，但客户端只消费了 `ids`。这类“服务端已经准备好了，客户端没接住”的问题通常隐蔽且影响大。重连快照是客户端恢复状态的最佳时机。

**行动项**：对照服务端事件 schema，逐一确认客户端是否完整处理了所有字段，尤其是 connect-time snapshot。

### 3. 基于本地数据变化做状态推断时，必须建立基线并处理“无基线”语义

新 compaction divider 可以作为压缩完成信号，但如果不记录开始时的基线，就无法区分新旧的 divider。若基线不存在，则不能进行推断，否则可能用旧数据误清或误启状态条。

**行动项**：在类似“根据数据变化推断事件”的逻辑中，强制设计 baseline 管理规则，并为 `nil` / 缺失基线定义明确的不可推断语义。

### 4. 跨平台同构逻辑应尽量统一抽象，避免两端重复踩坑

同一缺陷在 iOS 和 Android 各自独立存在，说明两端在 Compaction 状态管理上没有共享的设计预期。两端修复内容高度一致，未来应考虑抽象跨平台业务规则或至少共享测试用例。

**行动项**：将移动端关键状态机逻辑纳入跨平台一致性评审，至少统一状态转换与自愈测试场景。

## 预防措施

### 短期

- [ ] 在 iOS / Android 增加 reconnect 后错过 `context_compacted` 的集成测试。
- [ ] 审查现有 Socket 一次性事件，标记所有“只靠单事件清理”的 UI 状态。
- [ ] 验证 `generating_snapshot` 所有字段是否都有客户端消费方。

### 长期

- [ ] 将 Compaction 状态机从“事件驱动”迁移为“服务端快照 + 事件对账”模式。
- [ ] 建立移动端 Socket 断线重连的状态恢复规范，统一要求 connect-time snapshot 做完整本地状态重建。
- [ ] 为 iOS / Android 的 CompactionHeal 逻辑建立共享测试 fixture，避免两端行为漂移。
- [ ] 增加服务端 `compacting` 字段的文档，明确客户端在断线重连时的消费方式。

## 相关文档

- `ios-native/Alma/App/AppModel.swift` - iOS Socket 事件分发，新增 `generating_snapshot` 传递
- `ios-native/Alma/Chat/CompactionHeal.swift` - iOS Compaction 自愈判定逻辑
- `ios-native/Alma/Chat/ThreadModel.swift` - iOS 线程模型状态管理，保存 baseline 并调用自愈逻辑
- `ios-native/AlmaTests/CompactionHealTests.swift` - iOS 单元测试
- `android-native/app/src/main/java/me/yetone/alma/app/AppModel.kt` - Android Socket 事件分发，新增 `generating_snapshot` 传递
- `android-native/app/src/main/java/me/yetone/alma/chat/CompactionHeal.kt` - Android Compaction 自愈判定逻辑
- `android-native/app/src/main/java/me/yetone/alma/chat/ThreadModel.kt` - Android 线程模型状态管理
- `android-native/app/src/test/java/me/yetone/alma/chat/CompactionHealTest.kt` - Android 单元测试