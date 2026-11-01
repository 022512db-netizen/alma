# Postmortem: iOS 代理面板按钮显示与问题队列行为修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-304 |
| **严重级别** | P2 - 中等（用户体验与交互一致性问题） |
| **影响范围** | 所有使用 iOS 原生 Alma App 中 `AgentPaneView` 的用户；尤其涉及工具栏操作按钮，以及在代理处于 `blocked` 状态时通过 `AgentPromptBanner` 回答问题的用户 |
| **发生时间** | 2026-11-01 23:45 ~ 2026-11-01 23:54 (UTC+8) |
| **持续时间** | 约 9 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含 iOS 原生代理面板中的两个交互与视觉缺陷，均位于 `ios-native/Alma/Agents/AgentPaneView.swift`。

第一个问题是工具栏按钮视觉样式不一致。`Browse Files`、`Control Computer`、`iOS Simulators` 三个工具栏按钮没有显式设置 `tint`，因此回落到 iOS 系统默认的强调色（蓝色）。而同一工具栏区域的终端切换按钮和 `More` 按钮已经使用了 `Theme.Text.primary` 文本色。这导致工具栏看起来像是两组互不相关的控件：一组是蓝色强调色，另一组是白色文本色。

第二个问题更严重，涉及代理问题队列的行为。当代理进入 `blocked` 状态并等待用户回答时，界面会显示 `AgentPromptBanner`。在修复前，用户选择某个选项后，横幅并不会立即消失，而是会继续显示已选项，直到代理状态发生变化。如果代理在同一个 `blocked` 状态下有多个排队问题（例如多个子代理依次提问），用户回答完第一个问题后，第二个问题不会立即显示。此外，如果回答未能成功发送到 Mac，横幅会在本地回滚 `chosen` 并显示错误，但父视图并不感知这一失败，也无法持久化失败原因，导致后续队列行为混乱。

该问题在多个子代理排队提问或网络/点击确认失败时尤为明显，可能造成用户重复点击、下一个问题被隐藏、失败原因丢失等体验问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-01 23:45:48 | 修复“已回答问题立即离开，下一个排队问题顶替”的队列行为 | `452d2678` |
| 2026-11-01 23:54:31 | 修复代理面板工具栏按钮文本色不一致问题 | `0f2f9d95` |

## 根因分析

### 核心问题：同一视图内视觉主题不统一，且 `AgentPromptBanner` 的应答状态被封闭在子视图内部

两个缺陷表面上是独立的，但都源于 `AgentPaneView` 中状态与样式缺乏统一管理：

1. 工具栏按钮没有统一的主题修饰符，部分按钮遗漏 `.tint(Theme.Text.primary)`。
2. `AgentPromptBanner` 的关键交互状态（`chosen`、失败信息）仅存在于子视图本地，父视图无法感知“已回答”和“回答失败”等状态转换，因此无法立即隐藏旧问题并显示队列中的下一个问题。

---

### 问题 1: 工具栏按钮默认强调色与手动主题色不一致

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`

**问题**：`Browse Files`、`Control Computer` 和 `iOS Simulators` 三个 `ToolbarItem` 中的 `Button` 没有显式设置 `tint`，SwiftUI 在 iOS 上会为这些按钮应用系统默认强调色（accent blue）。而同一工具栏中的终端切换按钮和 `More` 按钮已经使用了 `Theme.Text.primary`，导致视觉上分成两组。

```swift
// 问题代码：缺少 .tint(Theme.Text.primary)
if sizeClass == .regular {
    if pane.cwd != nil {
        ToolbarItem(placement: .topBarTrailing) {
            Button("Browse Files", systemImage: "folder") { browseFiles() }
        }
    }
    ToolbarItem(placement: .topBarTrailing) {
        Button("Control Computer", systemImage: "display") { controlComputer() }
    }
    ToolbarItem(placement: .topBarTrailing) {
        Button("iOS Simulators", systemImage: "iphone") { showSimulators() }
    }
}
```

**修复**：为所有工具栏按钮显式添加 `.tint(Theme.Text.primary)`，保证整个工具栏区域使用同一种颜色语义。

```swift
// 修复代码：统一应用 .tint(Theme.Text.primary)
if sizeClass == .regular {
    if pane.cwd != nil {
        ToolbarItem(placement: .topBarTrailing) {
            Button("Browse Files", systemImage: "folder") { browseFiles() }
                .tint(Theme.Text.primary)
        }
    }
    ToolbarItem(placement: .topBarTrailing) {
        Button("Control Computer", systemImage: "display") { controlComputer() }
            .tint(Theme.Text.primary)
    }
    ToolbarItem(placement: .topBarTrailing) {
        Button("iOS Simulators", systemImage: "iphone") { showSimulators() }
            .tint(Theme.Text.primary)
    }
}
```

同时，顶部的显示/聊天切换按钮也补充了相同的 `.tint(Theme.Text.primary)`，避免其继续使用默认强调色。

---

### 问题 2: `AgentPromptBanner` 的“已回答”状态只存在于子视图，父视图无法推进问题队列

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`

**问题**：在 `AgentChatView` 中，当代理处于 `blocked` 状态时，父视图只根据 `pane.agentStatus == .blocked` 来决定是否显示 `AgentPromptBanner`。但用户是否已经回答了当前问题、回答是否发送失败、是否还有下一个排队问题，这些状态全部封装在 `AgentPromptBanner` 内部。

父视图原有代码：

```swift
// 问题代码：父视图只根据 agentStatus 决定显示横幅
} else if pane.agentStatus == .blocked {
    AgentPromptBanner(agents: agents, pane: pane) { composerFocus += 1 }.transition(.floatUp)
}
```

在 `AgentPromptBanner` 内部，用户选择选项后只会更新本地 `chosen`，不会通知父视图：

```swift
// 问题代码：选择后只更新局部 chosen；失败时也只回滚局部状态
withAnimation(Motion.bouncy) { chosen = option.number }
Task {
    guard let now = await confirm(seen) else { return }
    do {
        try await press(option.number, row: now.row(ofOption: index), in: now)
        if option.label.hasPrefix("Chat about this") { onChat() }
    } catch {
        withAnimation(Motion.snappy) {
            chosen = nil
            failure = error.localizedDescription
        }
        Haptics.notify(.error)
    }
}
```

这带来两个后果：

- 用户回答后，横幅不会立即消失。只要 `pane.agentStatus` 仍是 `blocked`，父视图就继续渲染同一个 `AgentPromptBanner`，队列中的下一个问题无法立刻顶替上来。
- 发送失败时，横幅虽然在本地显示错误，但父视图不知道失败发生，无法保存失败原因，也无法在后续重新显示时将原因带回来。

**修复**：将“已回答”状态提升到父视图 `AgentChatView`。

父视图增加两个状态：

```swift
// 修复代码：在 AgentChatView 中增加父级状态
@State private var answered: PendingPrompt?
@State private var notSent: String?
```

父视图只有在 `answered == nil` 时才显示横幅；用户回答后立即将当前问题写入 `answered`，使横幅马上消失：

```swift
// 修复代码：父视图驱动横幅显示与隐藏
} else if pane.agentStatus == .blocked && answered == nil {
    AgentPromptBanner(agents: agents, pane: pane, notSent: notSent) { prompt in
        notSent = nil
        withAnimation(Motion.snappy) { answered = prompt }
    } onNotSent: { reason in
        notSent = reason
        withAnimation(Motion.snappy) { answered = nil }
    } onChat: {
        composerFocus += 1
    }
    .transition(.floatUp)
}
```

`AgentPromptBanner` 内部选择选项后，立即通过 `onAnswer(seen)` 通知父视图，让父视图隐藏当前横幅并记录“已回答”的问题：

```swift
// 修复代码：选择后立即通过 onAnswer 通知父视图
withAnimation(Motion.bouncy) { chosen = option.number }
onAnswer(seen)
Task {
    guard let now = await confirm(seen) else { return onNotSent(nil) }
    do {
        try await press(option.number, row: now.row(ofOption: index), in: now)
        if option.label.hasPrefix("Chat about this") { onChat() }
    } catch {
        Haptics.notify(.error)
        onNotSent(error.localizedDescription)
    }
}
```

父视图新增 `watchAnswered()`，在回答后轮询代理屏幕，判断是否已经进入下一个问题，或者当前问题仍在等待。若检测到问题已变化，则清除 `answered`，让父视图重新评估并显示当前应显示的问题：

```swift
// 修复代码：轮询屏幕，判断下一个问题是否已经顶替
private func watchAnswered() async {
    guard let seen = answered else { return }
    for _ in 0..<8 {
        try? await Task.sleep(for: .milliseconds(500))
        guard !Task.isCancelled else { return }
        guard let text = try? await agents.screen(pane, ansi: true) else { continue }
        guard let now = PendingPrompt.parse(ANSIText.strip(text)) else { continue }
        if !(now.isSameQuestion(as: seen) && now.context == seen.context) { break }
    }
    guard !Task.isCancelled else { return }
    withAnimation(Motion.snappy) { answered = nil }
}
```

同时，`AgentPromptBanner` 在重新出现时，会接收父视图传入的 `notSent`，将上一次发送失败的原因显示出来：

```swift
// 修复代码：重新出现时注入失败原因
.task(id: pane.agentStatus) {
    chosen = nil
    if let notSent, failure == nil { failure = notSent }
    // ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `452d2678` | fix(ios): an answered question leaves at once, and the next one in line takes its place |
| `0f2f9d95` | fix(ios): the agent pane's bar buttons all wear the text color |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉混乱** | 中 | 工具栏按钮一部分为蓝色强调色，一部分为文本色，用户可能认为两组按钮功能类别不同 |
| **交互阻塞** | 高 | 用户回答代理问题后，横幅不会立即消失，下一个排队问题无法及时显示 |
| **失败反馈缺失** | 中 | 回答发送失败时，失败原因只在局部状态中回滚，父视图无法持久化并重新显示原因 |
| **多问题队列顺序异常** | 高 | 多个子代理依次提问时，前一个问题可能挡住后一个问题，用户无法顺畅推进 |
| **重复操作风险** | 中 | 用户可能因为横幅未变化而重复点击同一个选项，或误以为第一次点击没有生效 |

## 经验教训

### 1. 同一工具栏区域必须统一应用明确的主题修饰符

SwiftUI 在 iOS 上会给未设置 `tint` 的按钮应用系统默认强调色。如果同一区域的按钮有的设置了 `.tint(Theme.Text.primary)`，有的没有，就会出现颜色分裂。依赖系统默认值很容易在后续新增按钮时遗漏。

**行动项**: 抽象一个统一的 `AgentToolbarButton` 组件，内部强制执行 `.tint(Theme.Text.primary)`，后续所有代理面板工具栏按钮必须使用该组件。

---

### 2. 子视图不应独占异步交互流程中的关键状态

`AgentPromptBanner` 自己管理 `chosen`，导致父视图无法知道“用户已经回答”这一关键状态，也无法在回答失败后保留原因。对于跨视图、跨任务的状态转换，应该由父级或视图模型统一管理。

**行动项**: 建立 `AgentPromptBanner` 的纯 UI 组件边界，其状态由单独的 `AgentPromptBannerModel` 或父级状态驱动；子视图只负责展示和回调。

---

### 3. 外部终端屏幕驱动的 UI 需要同步真实状态，而不能只依赖本地点击状态

用户点击按钮只是发送了一个意图，不代表 Mac 端代理已经收到、问题已经切换。仅凭本地 `chosen` 无法判断下一个问题是否已经到达。本次修复通过轮询 `agents.screen` 并解析 `PendingPrompt`，让 UI 能够跟随真实终端状态推进队列。

**行动项**: 对所有依赖外部系统状态的 UI，补充以真实状态为准的同步机制；为 `watchAnswered()` 增加基于模拟屏幕输出的集成测试。

## 预防措施

### 短期

- [ ] 审查 `AgentPaneView` 中所有 `ToolbarItem`/`Button`，确认均已应用 `.tint(Theme.Text.primary)`
- [ ] 手工回归多子代理排队提问场景：回答问题后立即显示下一个问题
- [ ] 手工回归发送失败场景：横幅重新出现并携带失败原因
- [ ] 为 `AgentPromptBanner` 添加 SwiftUI Preview，覆盖正常、失败、队列推进状态

### 长期

- [ ] 抽象统一的代理工具栏按钮组件，防止后续新增按钮再次遗漏主题色
- [ ] 将 `AgentPromptBanner` 的交互状态模型化，避免子视图独占关键状态
- [ ] 为 iOS 代理面板增加 UI/E2E 测试，覆盖 `blocked` 状态下连续回答多个问题的流程
- [ ] 建立 SwiftUI 代码审查清单，重点检查 `tint`、父子状态边界、外部状态同步

## 相关文档

- `ios-native/Alma/Agents/AgentPaneView.swift` - 本次事故唯一的源文件，包含工具栏按钮样式修复和 `AgentPromptBanner` 队列行为修复。