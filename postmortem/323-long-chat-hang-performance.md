# Postmortem: 修复超长对话及智能体运行导致的卡死与渲染性能问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-323 |
| **严重级别** | P1 - 严重（用户体验与稳定性） |
| **影响范围** | iOS 端打开包含超长对话或长时间智能体运行记录的会话的用户；以及使用 cron 排程字段少于 5 个的用户 |
| **发生时间** | 2026-11-04 |
| **持续时间** | 约 2 小时 37 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

在 iOS 应用中，当用户打开一个包含超长对话（数千条消息）或一条用户消息后智能体连续运行数十轮的会话时，应用在启动阶段即出现白屏，持续约 10-20 秒后，被系统 watchdog 以 `0x8BADF00D` 异常代码杀死。每次重新启动并进入该会话时问题均复现，导致用户完全无法访问历史对话内容。

根因在于聊天视图的惰性布局机制存在多处性能陷阱：

1. 最新用户消息之后的所有内容被视为“尾部”，作为一个单独行在 `LazyVStack` 中急切布局，首帧前主线程执行大量布局工作，耗尽启动 watchdog 时限。
2. 即使使用 `LazyVStack`，在首帧前为估算整个列表长度，系统仍会实例化所有行，对于数千条消息的对话，在 `LazyStack.measureEstimates` 阶段耗时超过 20 秒。
3. 聊天视图在每一行的构建闭包内重复计算时间戳集合（遍历整个对话），导致每次渲染的复杂度为 O(行数 × 消息数)，加剧主线程卡顿。
4. 另外，在个人例行程序（Routines）列表中，对 cron 排程进行排序时，若排程字段少于 5 个，访问数组下标 `f[4]` 会越界崩溃。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 10:49 | 修复：超长 agent 运行不再导致启动卡死，并修复 cron 排序越界崩溃 | `6e9c7c0e` |
| 2026-11-04 12:03 | 修复：超长对话打开不再卡死，历史消息分页加载 | `9a15dab6` |
| 2026-11-04 13:27 | 修复：聊天时间戳每渲染一次计算而非每行 | `398d9e36` |

## 根因分析

### 核心问题：聊天视图在首帧前对大量消息进行了急切布局与重复计算

超长对话或智能体长时间运行导致消息数量激增，而聊天视图的惰性布局机制存在多处性能瓶颈，使得主线程在应用启动首帧前执行大量布局与计算工作，超出系统 watchdog 时限，最终应用被杀。同时发现一个独立的 cron 排序越界崩溃。

### 问题 1: 最新交换尾部未限制行数导致急切布局

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：`tailStart` 被定义为最后一条用户消息的索引，其后的所有消息（包括智能体的长序列回复）被视为“尾部”，作为一个单独的行放在 `LazyVStack` 中布局。当智能体在一条消息后连续运行数十轮时，尾部包含大量消息，所有这些内容在首帧前于主线程上急切布局，耗时超过启动 watchdog 限制，导致白屏并被杀。

```typescript
// 问题代码
private var tailStart: Int { model.messages.lastIndex(where: { $0.role == .user }) ?? 0 }
```

**修复**：限制尾部最多包含 12 行，超出部分放回惰性堆栈。当尾部被截断时，交换已经远高于阅读区域，因此禁用“保持”与气泡固定等依赖尾部起始的逻辑。

```typescript
// 修复代码
/// The tail is the last user message and everything after it — but never
/// more than `maxTailRows` rows. ...
private var tailStart: Int { Self.tailStart(model.messages) }
static let maxTailRows = 12
static func tailStart(_ messages: [ChatMessage]) -> Int {
    let floor = max(0, messages.count - maxTailRows)
    guard let user = messages.lastIndex(where: { $0.role == .user }) else { return floor }
    return max(user, floor)
}
private var tailCapped: Bool {
    let start = tailStart
    return start < model.messages.count && model.messages[start].role != .user
}
```

同时修改了 `holdHeight` 与布局中的 `holdTail` 条件，使用 `!tailCapped` 判断。

### 问题 2: Cron 排程字段不足导致排序越界崩溃

**文件**: `ios-native/Alma/Personal/RoutinesView.swift`

**问题**：在 `RoutineSchedule.sortKey` 中，仅检查 `f.count >= 2` 即访问 `f[0]` 和 `f[1]`，但返回键的格式化字符串使用了 `f[4]` 和 `f[2]`。当 cron 表达式字段少于 5 个时，访问 `f[4]` 会发生数组越界，导致应用崩溃（trap）。

```typescript
// 问题代码
guard f.count >= 2, let m = Int(f[0]), let h = Int(f[1]) else { return "8" + r.name }
return String(format: "%d%02d%02d", f[4] == "*" && f[2] == "*" ? 0 : 1, h, m)
```

**修复**：将字段数量检查改为 `f.count >= 5`，确保访问 `f[4]` 和 `f[2]` 前有足够字段，否则返回默认排序键。

```typescript
// 修复代码
guard f.count >= 5, let m = Int(f[0]), let h = Int(f[1]) else { return "8" + r.name }
return String(format: "%d%02d%02d", f[4] == "*" && f[2] == "*" ? 0 : 1, h, m)
```

### 问题 3: LazyVStack 首帧前实例化全部历史行导致布局超时

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：虽然使用了 `LazyVStack`，但在首帧前它仍会实例化行以估算整个列表长度（因为堆栈固定在底部，需要定位末尾）。对于数千条消息的对话，这会花费大量时间在 `LazyStack.measureEstimates` 上，超出启动 watchdog 的 20 秒限制，应用被杀。

```typescript
// 问题代码（ForEach 加载全部历史）
ForEach(model.messages.prefix(split)) { m in
    MessageRow(message: m, isLast: false, generating: model.isGenerating, stamped: stamps.contains(m.id))
        .equatable()
        .id(m.id)
}
```

**修复**：引入 `historyRows` 状态，初始值为 `ChatView.historyPage`（60），只加载最新 `historyRows` 行之前的消息，并通过“Load earlier messages”按钮分页加载更早的消息，避免首帧实例化所有行。

```typescript
// 修复代码
private var historyRows = ChatView.historyPage
static let historyPage = 60
static func historyStart(split: Int, rows: Int) -> Int { max(0, split - rows) }

// 在 body 中：
let historyStart = Self.historyStart(split: split, rows: historyRows)

// ForEach 改为：
if historyStart > 0 {
    Button {
        let first = model.messages[historyStart].id
        historyRows += Self.historyPage
        DispatchQueue.main.async { proxy.scrollTo(first, anchor: .top) }
    } label: {
        Text("Load earlier messages").font(.footnote)
    }
    .frame(maxWidth: .infinity)
    .padding(.vertical, 6)
}
ForEach(model.messages[historyStart..<split]) { m in
    MessageRow(message: m, isLast: false, generating: model.isGenerating, stamped: stamps.contains(m.id))
        .equatable()
        .id(m.id)
}
```

### 问题 4: 每行重复计算时间戳集合导致 O(N²) 主线程开销

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：`stamps` 属性内部遍历整个对话所有消息来计算带时间戳的消息集合。该属性在每一行的构建器内部读取，导致每次更新时对每个可见行都重新计算一次时间戳集合，复杂度为 O(行数 × 消息数)，在长对话中造成显著主线程卡顿，可能是启动白屏的另一个嫌疑因素。

```typescript
// 问题代码
ForEach(model.messages.suffix(from: min(split, model.messages.count))) { m in
    MessageRow(message: m, isLast: m.id == model.messages.last?.id, generating: model.isGenerating, stamped: stamps.contains(m.id))
        .equatable()
        .id(m.id)
}
```

**修复**：在 `body` 中一次性计算 `stamps` 和 `lastId`，然后传递给每一行。行为不变，但将复杂度降为 O(消息数 + 行数)。

```typescript
// 修复代码
let stamps = self.stamps
let lastId = model.messages.last?.id

// ForEach 内部：
MessageRow(message: m, isLast: m.id == lastId, generating: model.isGenerating, stamped: stamps.contains(m.id))
    .equatable()
    .id(m.id)
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6e9c7c0e` | fix(ios): a very long agent run no longer hangs the app at launch；同时修复 cron 排序越界 |
| `9a15dab6` | fix(ios): very long conversations open without hanging; earlier messages load a page at a time |
| `398d9e36` | fix(ios): the chat takes its time stamps once per render, not once per row |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用被杀** | 严重 | 打开超长对话或长串 agent 运行记录时，应用启动即白屏，持续 10-20 秒后被系统 watchdog 杀死，每次启动均复现。 |
| **数据不可访问** | 高 | 用户无法进入相关聊天线程查看或继续历史对话，可能丢失重要上下文。 |
| **崩溃** | 高 | 在个人例行程序（routines）列表中，如果存在 cron 表达式少于 5 个字段的排程，排序时数组越界导致应用闪退。 |
| **性能下降** | 中 | 长对话中每次渲染因时间戳重复计算导致主线程卡顿，影响交互流畅性。 |
| **用户体验受限** | 中 | 修复前无法正常使用超长对话；修复后需手动点击“Load earlier messages”逐页加载历史，但保证了启动性能。 |

## 经验教训

### 1. 惰性布局并非完全惰性，首帧布局需严格限制工作量

即使在 `LazyVStack` 中，为了滚动定位和长度估算，系统可能需要在首帧前实例化大量行。将“最新交换之后的所有内容”作为单行急切布局，或依赖惰性堆栈自动处理数千行，都会导致启动卡死。

**行动项**: 
- 为聊天视图添加首帧布局时间测试，确保极端消息数量（如 4000 条）下首帧布局 < 3 秒（已有测试 `ChatHistoryWindowTests`）。
- 审查其他使用 `LazyVStack` 且包含大量数据的视图，评估是否需分页或限制首帧行数。

### 2. 警惕在行构建器中执行全量遍历操作

在 SwiftUI 的行构建闭包中，每次渲染可能被调用多次（每个行一次），执行全量消息遍历等操作会将复杂度放大为 O(N²)。应在 `body` 或更高层统一计算并传递结果。

**行动项**:
- 代码审查：搜索 ForEach 行闭包中对全局或全量数据结构的属性读取，改为在外部计算一次。
- 添加性能分析工具，检测每帧主线程耗时超过阈值的操作。

### 3. 数组索引访问前必须校验字段数量

访问 `split` 后的数组元素时，必须确保数量满足索引要求。简单的 `count >= 2` 判断不足以保护 `f[4]` 的访问。

**行动项**:
- 对 RoutinesView 中的 cron 解析逻辑添加单元测试，覆盖字段不足、通配符等边界情况。
- 静态检查：查找通过 `split` 后直接索引的代码，确认索引范围。

## 预防措施

### 短期

- [ ] 合并三个修复并回归测试 iOS 端超长对话场景。
- [ ] 使用 XCTest 中的 `ChatHistoryWindowTests` 和 `ChatTailTests` 作为性能回归门禁（首帧布局时间 < 3 秒）。
- [ ] 审查其他可能存在 eager layout 的长列表视图，例如消息列表、智能体运行日志等。
- [ ] 为 RoutinesView 的排序函数添加测试，覆盖 cron 字段少于 5 个的情况。

### 长期

- [ ] 考虑引入虚拟化列表（如 UICollectionView 或 SwiftUI 新的 `ScrollView` + 分页 API），从根本上避免 LazyVStack 的首帧估算开销。
- [ ] 建立聊天消息数据分页加载机制，从数据源层面限制一次加载的消息数量。
- [ ] 在 CI 中增加性能测试套件，监控首帧布局时间和主线程卡顿。
- [ ] 对所有 `ForEach` 行闭包内的昂贵操作进行静态分析和 lint 规则，防止 O(N²) 回归。

## 相关文档

- `ios-native/Alma/Chat/ChatView.swift` - 聊天视图主要修改，涉及尾部限制、历史分页、时间戳计算优化。
- `ios-native/Alma/Personal/RoutinesView.swift` - 修复 cron 排序越界。
- `ios-native/AlmaTests/ChatHistoryWindowTests.swift` - 新增历史窗口性能测试，验证首帧布局时间。
- `ios-native/AlmaTests/ChatTailTests.swift` - 新增时间戳集合测试，验证 `PersonalStamp.stamped` 行为。