# Postmortem: 手机版又变得卡顿、不跟手（PM-331 同类问题复发）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-371（接 PM-331） |
| **严重级别** | P1：iOS 上滑动、拖动明显掉帧，手指拖着列表走不动 |
| **影响范围** | iOS 为主（120 Hz ProMotion 机型最重），Android 的 bot 头像有同样的循环 |
| **报告** | yetone，2026-12-20："手机版又重新变得异常卡顿，一点都不跟手" |

## 现象

聊天列表和聊天页滑动时一卡一卡的，手指拖动时内容跟不上手。PM-331 修好以后，最近几天又重新出现。

## 根因：又有东西每一帧都在重算，又有写入在没有变化时也通知了观察者

PM-331 的教训是：放在列表或聊天 cell 里的 `TimelineView(.animation)`，每一帧都会重算这个 cell 的整张 hosting 图。在 120 Hz 的机器上，这就是每秒 120 次。最近加进来的几处代码又踩进了同一个坑：

1. **Bot 实时头像（BotAvatarLive，12-20 上线）睡着以后还在一直动**。bot 被关掉时是 `.sleep` 心情，姿势里有一个随时间上下浮动的 `cy`，而 `moving(at:)` 把睡眠也算作"在动"。结果每一个显示被关掉的 bot 的地方都开着一个永远不停的 60 fps 时间线，包括 Alma 列表行、bot 侧栏卡片和群聊。`.thinking` 也一直按 60 fps 跑，而它的点每 1.5 秒才脉动一次。Android 的 `BotAvatarLive.kt` 也有同样的循环。
2. **12-19 的 00e7baac0（"touch follows the finger at 120 Hz"）把几处封顶一起去掉了**：
   - Shimmer（"思考中"文字的流光）从 `minimumInterval: 1/30` 改成了不封顶的 `TimelineView(.animation)`；
   - ThinkingOrb 从 1/30 改成了 `minimumInterval: nil`。在 ProMotion 机器上，这两个都会跑到 120 Hz。
   - 手指在水面上时，TouchRipple 的 surface 从每秒发布 30 次改成了每帧都发布（120 Hz）。每次发布都要新建一张 CGImage，并写一次 `@Observable` 的 `state`。屏幕上每一行文字的 `TouchRippleLeaf` 都在 body 里读了这个 `state`，所以每次发布都会让每一行在它所在的 cell 里重新求值一遍。手指放在屏幕上时，这部分开销变成了原来的 4 倍，正好对应"不跟手"。水效默认是关的，打开了的用户受影响最重。

   模拟器只有 60 Hz，所以这些问题在模拟器上都看不出来。
3. **`@Observable` 上的无效写入**。`generating_snapshot` 每次都会给 `threads` 里的每个元素写一遍 `isGenerating`，哪怕值没有变。只要写了一个元素，整个 `threads` 数组的观察者就都会被通知，ThreadsView 等大视图因此整体重算。同样的情况还有：
   - `generatingIds` 和 `subagentSnapshotIds` 每次都整体赋值；
   - `thread_generating` 对不存在的 id 也会调用 `remove`；
   - `BotsModel.handleThreadGenerating` 每次都写 `speakingByThread`；
   - `bumpThreadActivity` 每来一条消息就把所有聊天整体排序一遍。

   回复流式输出时，这些事件密集地到达，于是列表在用户滑动的同时不停地重算。
4. **`HerdrChatMade.find` 对每一个工具输出都跑一遍正则**。一个回复行的 body 每次求值都会调用 `find` 三次。长工作日志里有几十个工具输出，每个都先把内容拼成一个字符串，去掉颜色码，再用正则匹配一遍。

## 证据

- 在 mac1 模拟器（60 Hz）上用 ScrollStress 跑 A/B，比较 12-19 的 b7c6569b7 和当前 main（关水效、不按手指）。稳态没有可测的退化，main 线程每帧约 5–6.5 ms。说明退化不在滚动本身的热路径上，模拟器的 60 Hz 也测不出 120 Hz 下的开销。
- 开水效、按住手指的 A/B 中，新旧两版的 `wetLines` 都是 0/frame。也就是说，模拟的手指根本没有让水面发布，这一组数据不能用来说明 TouchRipple 的情况。TouchRipple 的问题是对照 00e7baac0 的 diff 读代码找到的。
- 空闲 CPU：herdr 列表约 96 ms/s，聊天页约 38 ms/s，新旧一样。空闲时主线程里 Alma 自己的代码主要是 AgentWorkingIndicator（上限 25 fps，12-08 起就是这样，不属于这次的退化）。
- 代码审计找到了上面 4 处：
  - 00e7baac0 去掉的三处封顶，它们在 120 Hz 机器上让开销翻了一倍到四倍；
  - 12-20 上线的、永远不停的 bot 头像循环；
  - 回复流式输出期间密集发生的无效写入；
  - 每行都要跑的正则。

  前两处正好落在"又变卡"的这两天里。

## 修复

1. **BotAvatarLive（iOS 和 Android）**：
   - 睡眠姿势不再上下浮动，`moving` 不再把睡眠算作在动。心情切换的动画播完（0.62 s）以后，时间线就停下来。
   - 思考时的点脉动降到 30 fps，心情切换的过程仍然用 60 fps。
   - iOS 的 `onChange(of: mood)` 在 700 ms 后让 body 重新求值一次，好把时间线停掉或者降频。
2. **Shimmer 和 ThinkingOrb**：限制在 `minimumInterval: 1.0 / 60`。30 fps 看起来会卡，120 fps 又是两倍的开销。**TouchRipple**：手指在水面上时每秒最多发布 60 次，手指离开、水面平静下来的过程中每秒最多 30 次。波动模拟本身仍然按 120 Hz 计算。
3. **AppModel 和 BotsModel 只在值真的变化时才写**：
   - `generating_snapshot` 只写变化了的那几个元素的 `isGenerating`；`generatingIds` 和 `subagentSnapshotIds` 不相等时才赋值。
   - `thread_generating` 只在 id 原来在集合里时才 remove 或 insert。
   - `speakingByThread` 不相等时才写。
   - `bumpThreadActivity` 把那一个聊天挪到它该在的位置，不再整体排序。
4. **HerdrChatMade.find**：先用 `mentions()` 在 JSON 里递归找 `"Herdr chat"`，不拼接字符串。找不到的工具输出直接跳过，不再跑正则。

测试：
- iOS `BotAvatarLiveTests.testLastingMoodsAreCheap`
- Android `BotAvatarLiveTest`（睡眠在 6 s 时不再动，`cy` 保持不变）

## 教训

1. **任何放进列表或聊天 cell 的 `TimelineView(.animation)` 都必须写 `minimumInterval`，而且必须有结束的时候。**为了"跟上 120 Hz"去掉封顶之前，先数一数每一帧会让多少个视图重新求值：一行文字的 body 重算 120 次，比画面晚到一帧要慢得多。"一直显示的状态"（睡眠、空闲、等待）应该是一张静态画面，只有状态切换的那一下才动。
2. **模拟器是 60 Hz**。在模拟器上不卡，不代表 120 Hz 的真机上不卡。评审动画代码时，要按 120 Hz 来估算开销。
3. **`@Observable` 上的写入本身就是一次通知**，值相同也一样。对数组元素的写入会通知整个数组。处理高频事件（WebSocket 的生成状态、流式输出）时，一律先比较，有变化才写。
4. **视图 body 里调用的函数要便宜**。它会在每次求值时运行，在一个回复行里还可能被调用好几次。能先用廉价条件排除的，就不要直接去跑正则。
