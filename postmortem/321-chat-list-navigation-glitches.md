# Postmortem: 聊天列表导航与状态异常修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-321 |
| **严重级别** | P1 - 高（iOS 端核心导航与列表交互异常） |
| **影响范围** | iOS 原生客户端中使用聊天列表、搜索、Duo 布局及下拉刷新的用户 |
| **发生时间** | 2026-11-04 04:21 ~ 04:45（北京时间） |
| **持续时间** | 约 24 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

iOS 原生客户端中同时存在三类与聊天列表导航和状态管理相关的异常：

1. **聊天无法打开**：在聊天列表中点击任意历史聊天行没有任何反应，受影响的包括普通 `NavigationLink` 行，以及 iPad 侧边栏中带标签的聊天行。原因是搜索框“选中结果后收起键盘”的 `TapGesture` 被同时注册在整个 `List` 上，SwiftUI 识别到该点击后会取消 `List` 自身行选择所等待的触摸事件。
2. **Duo 导航视觉闪烁**：Duo 模式侧边栏在页面滑动切换过程中，会在悬浮按钮和轨道按钮之间闪烁，表现为页面上的“玻璃状漂浮块”；从页面返回列表时，页面列会先被清空，导致“No chat open”占位文案短暂闪现。
3. **下拉刷新无限循环**：当 Alma 行在列表顶部展示时，Alma 行与下方第一个聊天行同时上报下拉位移，导致两个 probe 在每次布局时触发刷新，spinner 持续不消失；刷新也没有超时保护，网络请求若被卡住会永久显示刷新状态。

该问题未导致数据丢失或数据泄漏，但直接破坏了 iOS 端聊天列表的核心导航可用性，并带来持续的视觉干扰。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 04:21 | 修复列表在页面旁边反复刷新、spinner 永不停止的问题 | `5df5611c` |
| 2026-11-04 04:41 | 修复 Duo rail 滑动时玻璃块闪烁，以及返回时闪现“No chat open” | `879b942c` |
| 2026-11-04 04:45 | 修复点击聊天列表中的聊天无法打开的问题 | `e570bc0e` |

## 根因分析

### 问题 1: 全局 TapGesture 取消 List 行选择导致聊天无法打开

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：搜索字段通过 `simultaneousGesture` 在整个 `List` 上叠加了一个 `TapGesture`，用于用户在搜索结果中选中某个聊天后收起键盘。SwiftUI 中，当这个手势被识别为点击后，会取消 `List` 自身行选择依赖的触摸事件，导致所有 `NavigationLink` 行和侧边栏中被标记的聊天行无法响应点击。

```swift
// 问题代码
.simultaneousGesture(TapGesture().onEnded { if focused { focused = false } })
```

同时，`ListSearch` 只有 `query` 绑定，无法感知当前页面是否已经切换到新的聊天。

```swift
// 问题代码
.modifier(ListSearch(query: $query))
```

**修复**：移除全局点击手势，改为监听 `path.last` 的变化。当用户选中某个聊天并压入导航栈顶时，`openPage` 发生变化，此时再收起键盘。`ListSearch` 接收 `openPage` 参数。

```swift
// 修复代码
.modifier(ListSearch(query: $query, openPage: path.last))
```

```swift
// 修复代码
private struct ListSearch: ViewModifier {
    @Binding var query: String
    /// The page on top of the stack: a new one means a chat was picked.
    var openPage: String?
    @FocusState private var focused: Bool
    ...
    // 原来的 simultaneousGesture 被移除
    .onChange(of: openPage) { _, _ in if focused { focused = false } }
```

---

### 问题 2: RailProbe 在滑动过渡期间误报状态导致轨道按钮闪烁

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`

**问题**：`RailProbe` 用于检测页面是否靠在 Duo rail 旁。若检测到不在 rail 旁，会切换 UI 按钮样式。但在页面推入或弹出过程中，模块会在某一瞬间检测到页面边缘没有完全贴合 rail，误认为 rail 已经消失，于是将 rail 按钮切换为悬浮按钮；过渡结束后又切回来。这个短暂来回切换表现为页面上的“玻璃块闪烁”。

```swift
// 问题代码
let value = insets.right > 40 && insets.left < 1
    && right >= window.bounds.width - insets.right - 1
DispatchQueue.main.async { [report] in report(value) }
```

**修复**：在 `awaitingTransition` 为 true 时，忽略那些值为 `false` 的读数，防止过渡中的瞬时布局被当成真实状态变化上报。

```swift
// 修复代码
// Mid-slide (a page pushed over this one, or popped off it) the
// edge stops short of the rail for a moment: that is not the
// rail going away. Reporting it swapped the rail's buttons for
// the floating ones and back, a glass blob over the page.
if awaitingTransition, !value { return }
DispatchQueue.main.async { [report] in report(value) }
```

---

### 问题 3: 返回操作先清空页面列导致“No chat open”占位闪现

**文件**: `ios-native/Alma/Threads/DuoHome.swift`, `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：Duo 折叠宽度下，点击返回按钮时，原逻辑立即将 `path` 重置为 `[]` 或 `[AgentRoute.home]`。这会在滑动返回列表动画开始之前就清空页面列，SwiftUI 因此短暂显示“No chat open”占位页面，造成返回过程中内容闪一下再消失。

```swift
// 问题代码
private func duoBack() { path = inAgents ? [AgentRoute.home] : [] }
```

**修复**：新增 `DuoHomeController.closePage(then:)`，先执行 `show(.primary)` 触发返回动画，并通过 `transitionCoordinator` 等待动画完成后再调用 `done()` 清空页面状态。`ThreadsView` 的 `duoBack` 优先调用该控制器。

```swift
// 修复代码
func closePage(then done: @escaping () -> Void) {
    guard isViewLoaded, !folded, split.isCollapsed, open else { done(); return }
    open = false
    split.show(.primary)
    if let transition = primary.transitionCoordinator ?? secondary.transitionCoordinator {
        transition.animate(alongsideTransition: nil) { _ in done() }
    } else {
        done()
    }
}
```

```swift
// 修复代码
private func duoBack() {
    guard let controller = DuoHomeController.current else { return closePage() }
    controller.closePage { closePage() }
}
```

---

### 问题 4: 多个下拉刷新 probe 同时上报导致无限刷新

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：Alma 行展示在列表顶部时，它与下方第一个聊天行都配置了下拉刷新 probe。两个 probe 之间的间距约为 100pt，每次列表重新布局时都会同时满足触发条件并触发刷新，导致刷新不断重复，spinner 永不停止。同时，原刷新逻辑没有超时处理，一旦网络请求卡住，刷新状态会无限挂起。

```swift
// 问题代码
@State private var refreshing = false

private func startRefresh() {
    withAnimation(Motion.snappy) { refreshing = true }
    Task {
        let started = Date()
        try? await app.refreshThreads()
        let remaining = 0.7 - Date().timeIntervalSince(started)
        if remaining > 0 { try? await Task.sleep(for: .seconds(remaining)) }
        withAnimation(Motion.snappy) { refreshing = false }
    }
}
```

```swift
// 问题代码
.pullProbe(true) { pulled(to: $0) }
.pullProbe(true) { pulled(to: $0) }
.pullProbe(pinned.isEmpty && i == 0) { pulled(to: $0) }
.pullProbe(probe) { pulled(to: $0) }
```

**修复**：引入 `personalOnTop` 状态，确保只有列表最上层的那一行负责上报下拉位移。Alma 行在顶部时，其他行不再上报；没有 Alma 行时，才由空状态、置顶分组头或第一行上报。同时加入 `refreshRound` 和 `endRefresh(round:)`，避免旧任务覆盖新状态，并提供 15 秒超时兜底。

```swift
// 修复代码
@State private var refreshRound = 0

private func startRefresh() {
    refreshRound += 1
    let round = refreshRound
    withAnimation(Motion.snappy) { refreshing = true }
    Task {
        let started = Date()
        try? await app.refreshThreads()
        let remaining = 0.7 - Date().timeIntervalSince(started)
        if remaining > 0 { try? await Task.sleep(for: .seconds(remaining)) }
        endRefresh(round)
    }
    // A fetch stuck on a stalled link must not leave the spinner up:
    // the list still updates when the fetch lands.
    Task {
        try? await Task.sleep(for: .seconds(15))
        endRefresh(round)
    }
}

private func endRefresh(_ round: Int) {
    guard round == refreshRound, refreshing else { return }
    withAnimation(Motion.snappy) { refreshing = false }
}
```

```swift
// 修复代码
private var personalOnTop: Bool { personalEntryShown && !searching }

.pullProbe(!personalOnTop) { pulled(to: $0) }
.pullProbe(!personalOnTop) { pulled(to: $0) }
.pullProbe(!personalOnTop && pinned.isEmpty && i == 0) { pulled(to: $0) }
.pullProbe(probe && !personalOnTop) { pulled(to: $0) }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5df5611c` | 修复列表在页面旁边反复刷新、Alma 行下 spinner 永不停止的问题 |
| `879b942c` | 修复 Duo rail 滑动时玻璃块闪烁，以及返回时闪现“No chat open” |
| `e570bc0e` | 修复搜索字段点击手势拦截，导致聊天列表无法打开的问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **核心导航不可用** | 严重 | 在搜索框存在时，用户无法点击打开任何历史聊天 |
| **视觉闪烁** | 中 | Duo rail 在滑动切换页面时，会出现玻璃状按钮块闪烁 |
| **返回体验异常** | 中 | 返回列表时会短暂闪现“No chat open”占位页面 |
| **性能与视觉干扰** | 中 | 列表可能反复刷新，spinner 长时间不消失 |
| **用户困惑** | 低 | 点击无响应、刷新不停会让用户重复操作或认为客户端已失效 |

## 经验教训

### 1. 不要用全局手势覆盖系统交互

SwiftUI 中 `simultaneousGesture` 会被同时识别，但一旦识别为点击，可能取消 `List` 行选择所依赖的触摸。类似“点击后收起键盘”的行为应绑定到最终状态变化上，而不是直接拦截整个列表的点击。

**行动项**: 审查所有注册在 `List`、`ScrollView`、`NavigationLink` 上的 `TapGesture`，确认是否存在拦截系统行选择或导航行为的风险。

### 2. 过渡动画期间避免读取瞬时布局状态

页面推入、弹出、折叠、展开等动画过程中，几何和布局读数会产生瞬时值。将这些瞬时值直接作为 UI 状态切换依据，会导致控件在短时间内反复切换。应该在状态探针中增加过渡期保护或防抖。

**行动项**: 为所有基于几何读数/布局探针的状态切换建立统一过渡期保护机制，避免在 `awaitingTransition` 或动画进行中上报瞬时状态。

### 3. 清理页面内容的时机应在动画之后

返回上一页时，不应在滑动动画开始前清空页面内容。需要先触发返回或展开动画，等待 `transitionCoordinator` 完成后再清理路径和页面状态。

**行动项**: 检查所有返回、关闭页面、展开/收起导航的操作，确保内容清理与过渡生命周期正确协调。

### 4. 下拉刷新等全局 UI 信号必须有单一数据源和超时保护

多个 probe 同时上报会导致刷新循环。应以最上层元素作为唯一触发源，并使用轮次标记防止旧任务覆盖新状态。对于网络刷新，必须有超时兜底，避免 spinner 无限挂起。

**行动项**: 为所有异步刷新、加载、切换状态增加 token/round 保护与超时机制。

## 预防措施

### 短期

- [ ] 梳理 `ThreadsView` 中所有 `simultaneousGesture`、`TapGesture` 和 `onChange(of:)` 手势交互，记录并替换会拦截列表行选择的手势。
- [ ] 审查 `RailProbe`、`pullProbe` 等几何探针在动画和布局过渡中的上报逻辑，加入防抖或过渡期忽略。
- [ ] 为 `startRefresh()` 类异步状态切换补充单元测试，覆盖超时、重复触发和旧任务覆盖场景。

### 长期

- [ ] 建立 iOS 端导航与布局状态探针规范，统一处理 `awaitingTransition`、`transitionCoordinator` 与瞬时布局读数。
- [ ] 为 Duo、Split View、侧边栏和搜索列表建立关键导航场景 XCUITest，覆盖点击聊天、返回列表、切换 rail 和下拉刷新。
- [ ] 抽象下拉刷新组件，为所有触发源实现“单一上报者 + 轮次 token + 超时保护”的标准模式。

## 相关文档

- `ios-native/Alma/Threads/ThreadsView.swift` - 主要修复列表搜索、返回导航与下拉刷新状态管理
- `ios-native/Alma/Agents/AgentPaneView.swift` - Duo RailProbe 过渡状态误报修复
- `ios-native/Alma/Threads/DuoHome.swift` - DuoHomeController 返回动画协调修复