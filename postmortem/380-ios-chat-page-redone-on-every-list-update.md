# Postmortem: iOS 别的对话每更新一次，打开的对话页和首页就整个重算一次

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-380（接 PM-379） |
| **严重级别** | P2：其他对话有未读时，后台每来一条对话更新，对话页主线程就多花约 10 ms（模拟器上），正在滚动或输入时表现为一顿 |
| **影响范围** | iOS 手机上的对话页（`ChatView`，iPad 和 Duo 不显示该角标，不受影响）；手机默认首页（`PersonalHomeView`，从它打开的每个页面下面都压着它） |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

对话页返回按钮旁的未读角标（`otherUnseenReplyIDs`）直接在 `ChatView` 的 body 里计算：

```swift
(app.needsYouThreads.map(\.id) + app.shownUnseenReplies.map(\.id)).filter { … }
```

`shownUnseenReplies` 和 `needsYouThreads` 都会遍历 `app.threads`。在 Observation 下，body 读了什么，什么变了 body 就重算，于是 `ChatView` 依赖整个对话列表。只要还有其他对话未读，Mac 发来的任何 `thread_updated`（别的对话回复结束、改标题、agent 在干活）都会让当前对话页整体重算，哪怕角标上的数字没变。

没有未读时两个属性会提前返回、不读列表，所以平时测不出来；有未读时反而最常见。

首页（个人主页，手机默认首页）更直接：为了发现"当前对话在 Mac 上被删了"，它在 body 里写了 `.onChange(of: app.threads.map(\.id))`。这既订阅了整个对话列表，每次重算还要把 2000 个 id 拼成数组再逐个比较。首页压在从它打开的每个页面下面，所以在任何页面里，后台每来一条对话更新，首页都要整个重算一遍。

## 发现过程

新增 `ChatPageListUpdateTests`：2000 个对话，其中 2 个未读，打开一个对话后让另外 10 个对话各更新一次，统计 `ChatView` body 的次数和耗时（mac1，iPhone 17 Pro / iOS 27.2 模拟器）：

| | body 次数 / 10 次更新 | 主线程耗时（10 次合计） |
|------|------|------|
| 修复前 | 10 | 98.3 ms |
| 修复后 | 0 | 28.3 ms |

首页（`PersonalHomeView` 单独挂载，未连 Mac、没有挂对话，真实情况更重）：

| | body 次数 / 10 次更新 | 主线程耗时（10 次合计） |
|------|------|------|
| 修复前 | 10 | 41.6 ms |
| 修复后 | 0 | 29.4 ms |

修复前每次约 9.8 ms，已超过 120 Hz 一帧 8.3 ms 的预算；真机比 Mac 上的模拟器更慢。

## 修复

- 新增 `ObservedSelector`（`Threads/ThreadListMemo.swift`）：在观察追踪下计算，读到的数据变了就自己在主线程上再算一遍，**只有结果不同才通知视图**。`ObservedMemo` 是数据一变就通知，适合列表页（列表本来就要显示每个对话），不适合只关心"还有哪几个对话在等"的对话页。
- `ChatView.otherUnseenReplyIDs` 改为通过 `ObservedSelector` 计算，key 为当前对话 id。
- 首页改为只观察"当前对话是否在列表里"（`PersonalThread.Listed`，同样通过 `ObservedSelector`）；仍然只在同一个对话从列表消失时才去问 Mac，语义与原来的 `leftList` 一致。
- Android 不受影响：`ChatUnreadBackBadge` 是单独的 composable，列表变化只重组角标本身（PM-379 已加 `remember`）。

## 验证

- `ChatPageListUpdateTests`：对话页和首页在 10 次无关更新中 body 都是 0 次（先做一次预热更新）；随后又有一个对话回复结束，对话页会重算、角标会更新。`ObservedSelector` 单测：结果不变时不通知，结果变化时通知一次；`leftList(Listed)` 只在同一个对话离开列表时为真。
- `NewRepliesTests`（11 个）、`ThreadFetchStormTests`（8 个）、`ThreadNavigationCostTests` 通过。亮色、暗色截图中对话页角标正常显示 "• 3"。

## 教训

- SwiftUI 的 body 里读一个"遍历全部对话"的计算属性，就等于订阅了整个对话列表。大页面里只需要一个小结果时，要么拆成单独的小视图，要么用只在结果变化时通知的选择器。
- 性能测试要覆盖"有未读、有等待"的状态：提前返回的分支会把问题藏起来。
