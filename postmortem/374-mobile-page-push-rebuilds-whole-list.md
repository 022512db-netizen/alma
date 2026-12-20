# Postmortem: 手机端每次打开 / 返回一个页面，都把整个对话列表重新算一遍、每一行重新建一遍

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-374（接 PM-331、PM-371、PM-372、PM-373） |
| **严重级别** | P1：对话多的用户，每点一下（打开对话、返回、切页）都先卡一下才动 |
| **影响范围** | iOS 对话列表（最近、项目、GTD 三种布局）；Android 对话列表的分组嵌套 |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

### iOS：`path` 是列表页自己的状态

`ThreadsView` 用 `@State path` 驱动 `NavigationStack(path:)`，body 里很多地方读它（`onChange(of: path)`、`inAgents`、行背景的 `path.first == id`）。所以每次 push / pop，整个 `ThreadsView.body` 都要重跑，而 body 里有两类全量工作：

1. **列表重新整理**：`rows` 每次都对全部对话做过滤、分项目或 GTD 分组、父子嵌套（`ThreadGrouping.nested`）、计数。
2. **每一行重新构建**：`ForEach` 的闭包捕获了变化后的 `ThreadsView`，SwiftUI 会对每个子项重跑闭包（`ForEachChild.updateValue`）。`row()` 一次性搭出整条修饰链（`contextMenu`、`swipeActions`、`listRowBackground`、`NavigationLink`）。

在 mac1 上对模拟器进程采样，2000 条对话、每次 push：主线程 6789 个样本里，有 1910 个落在重跑 recents 的行闭包上；其中 `row()` 占 680 个，光是构建 `contextMenu` 就约 531 个。这些都在页面开始动之前同步执行。

### iOS：触感反馈每次新建生成器

`Haptics` 每次调用都新建 `UI*FeedbackGenerator`，Taptic Engine 先要唤醒，震动比手指晚一拍，让点击显得更"肉"。

### Android：嵌套每次重组都算

`ThreadsView.kt` 里 `ThreadGrouping.nested(...)` 直接写在组合中，任何一次重组（包括 `path.ids` 变化）都对每个项目 / GTD 分区重算。

## 修复

- **`ObservedMemo`**（`ios-native/Alma/Threads/ThreadListMemo.swift`）：列表整理的结果按 key 缓存。key 是视图自身状态（搜索词、稍后、布局、项目范围、排序等）；计算放在 `withObservationTracking` 里，模型一变就标脏并推进一个被 body 读取的 `generation`，所以模型变化照样会刷新。`path` 变化时直接复用结果。
- **行缓存**（`ThreadListCell` + `ThreadListCellKey`，`.equatable()`）：`ForEach` 闭包只造一个小 struct，key 包含该行从视图状态读的全部内容（thread、参数、`picked = path.first == id`、选择模式下是否勾选、布局、稍后、split、showsGroups、probe/topProbed）。key 不变，SwiftUI 就不再进入行的 body。行从模型读的内容（工作中、草稿、收藏中……）由行自己的 body 跟踪，不会过期。行背景不再直接读 `path`，改为接收 key 里的 `picked`。
- **`laterRaw` 解码缓存**：每一行都要问"稍后"，原来每行都把 JSON 解一遍。
- **Haptics**：每种生成器只建一个，触发后立刻 `prepare()`。
- **Android**：`nested` 改为 `remember(filtered)` / `remember(groups)` / `remember(gtd)`。

## 验证

`ThreadNavigationCostTests`（mac1，iPhone 17 Pro / iOS 27.2 模拟器，Debug）：把 `ThreadsView` 放进窗口，连续 push 9 次，统计每次的中位耗时：

| 布局（2000 条） | 修复前 | 修复后 |
|------|------|------|
| 最近 | 343 ms | 77 ms（20 条时 67 ms） |
| 项目 | 268 ms | 146 ms |
| GTD | 151 ms | 120 ms |

9 次 push 里列表整理 0 次（断言 ≤ 2 次）。`ThreadListRenderTests`、`ThreadGroupingTests`、`NewRepliesTests`、`AgentsPathTests` 全部通过。`BackKeepsChatListTests.testNotificationForTheOpenChatKeepsTheListUnderIt` 在未改动的基线上同样失败，与本次无关。

Android：mac2 上 `me.yetone.alma.threads.*` 单测和 `assembleDebug` 通过。

## 教训

- 导航状态放在列表页自己身上时，每次 push / pop 都会让整个列表页重新求值。body 里任何"遍历全部对话"的工作都必须有缓存，而且缓存要同时覆盖视图状态（key）和模型状态（observation）。
- `ForEach` 闭包里不能直接搭一整行重量级修饰链：父视图一变，SwiftUI 会对每个子项重跑闭包。行要包进 Equatable 的小 struct，并且行里不能读高频变化的父状态（例如 `path`），要换成按行计算好的值。
- 测量要在真实规模下做（2000 条），20 条时几乎看不出来。
