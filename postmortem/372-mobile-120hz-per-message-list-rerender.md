# Postmortem: 回复流式输出时，手机版的聊天列表和聊天页仍然每条消息重算（PM-371 续）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-372（接 PM-331、PM-371） |
| **严重级别** | P2：120 Hz 机型上回复流式输出时滑动掉帧、拖动不跟手 |
| **影响范围** | iOS 和 Android；聊天越多（HQ 上 1909 个）越重 |
| **来源** | `/loop` 目标："手机版丝滑流畅跟手无卡顿，流畅度到达 120 帧"，2026-12-21 代码审计 |

## 根因

120 Hz 下一帧只有 8.33 ms 主线程时间。PM-371 修掉了永远不停的循环和无效写入，审计发现还有几处"每条消息一次"的重活：

1. **每条 `message_updated` 都写一次 `threads`**。`bumpThreadActivity` 在 PM-371 已经从整体排序改成挪一个元素，但写入本身没有省：agent 干活时一秒几条 `message_updated`，每条都产生一个新的 `updatedAt`，于是每条都写 `threads`。iOS 上整张聊天列表（被聊天页盖着也一样，NavigationStack 的根视图仍在观察）跟着重算，PM-331 量过 2000 个聊天时一次约 0.19 s；Android 上每次还要 `sortedByDescending` 整个列表，再让所有读 `threads` 的 composable 重组。
2. **Android `generating_snapshot` 每次都 `threads.map { copy }`**，`thread_generating` 每次都 `patchThread`，值没变也产生新列表（PM-371 在 iOS 修了，Android 没跟上）。
3. **Android 盖在下面的页面每帧都画**。NavStack 里栈顶下一页 alpha 一直是 1，静止时被不透明的栈顶整页盖住仍然完整绘制（含列表和毛玻璃模糊），每帧填充量翻倍。
4. **Android 每行在每个滚动帧都写状态**：`ContextMenuAnchor` 和回答锚点在 `onGloballyPositioned` 里写 `mutableStateOf`，滚动时每帧每行一次写入、一次失效。
5. **Android 消息行每次重组重新分组**：`groupedParts` / `foldedActivity` 用 `last.ps + p` 累加，O(n²)；`AssistantRow` 里 workOnly、notice、groups 等派生值没有 `remember`；`ThreadsView` 每次重组新建 `RowActions`，让每一行都跟着重组。
6. **Android ThinkingOrb、Shimmer 不封顶**，120 Hz 机型上每帧都写相位状态（iOS 在 PM-371 已封顶 60 fps）。
7. **iOS `isSilentReply` 每次 flush 把整段回复拼接、trim 一遍**再跑正则，只为判断是不是几十个字符的"（无输出）"。`ThreadModel.replace` 从头找被更新的消息，而它几乎总是最后一条。

## 修复

1. **iOS/Android `bumpThreadActivity(coalesce:)`**：`message_added` / `message_updated` 带来的新时间，如果聊天已经在它该在的位置（不需要挪动），且比列表里的时间新不到 20 s，就先记在 `heldActivity`（不被观察）里，不写 `threads`。需要挪位置、超过 20 s、或 `thread_generating` / `generation_completed` 到来时，连同记下的时间一起写入。已读判断（`markReplySeen` / `postReadIfNew`）用 `latestActivity` 读含记下时间的最新值。
2. Android `generating_snapshot` / `thread_generating` 只在有行真的变化时才写 `threads`，只换变化的元素。
3. NavStack：栈顶静止时下面那页 alpha 为 0，只在滑动转场期间可见。
4. 锚点改成在 `onPlaced` 里存 `LayoutCoordinates`，读的时候（打开菜单、落到回答处）才算位置；滚动时不写任何状态。
5. `groupedParts` / `foldedActivity` 原地追加，线性；`AssistantRow` 的派生值按 message 记忆；`RowActions` 记忆并标 `@Stable`。
6. ThinkingOrb、Shimmer 按 60 fps 更新相位（`Motion.FRAME_60_NANOS`）。
7. iOS `isSilentReply` 先按 UTF-8 字节数早退（超过 1024 字节不可能是哨兵）；`replace` 改用 `lastIndex`。

## 验证

- iOS：`ThreadGroupingTests.testMessageUpdatesInPlaceAreHeldBack`——已在顶部的聊天连来 9 条 `message_updated`，`withObservationTracking` 确认 `threads` 没有被写；另一个聊天升上来时立即写入；`generation_completed` 把记下的时间写回。原有 `testLiveEventsPromoteUpdatedThread` 仍然通过。
- Android：`:app:testDebugUnitTest :app:assembleDebug`。

## 教训

- "只挪一个元素"还不够：对 `@Observable` / `mutableStateOf` 来说，**写一次就是整张列表重算一次**。高频事件到达时先问"这次写入会让屏幕上有什么变化"，没有变化就不要写，把值记在不被观察的地方，等真正需要时一次写入。
- iOS 上修掉的问题要同一轮在 Android 上找一遍（PM-371 的 `generating_snapshot` 修复只做了 iOS）。
- 被盖住的页面、每帧写状态的布局回调，在 60 Hz 模拟器上都不显眼，审计时要专门找。
