# Postmortem: 打开对话时，返回按钮旁的未读角标把整个对话列表扫了 n² 遍

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-379（接 PM-377、PM-378） |
| **严重级别** | P2：对话越多，点开对话卡得越久；几千个对话时打开一次对话主线程多花几十毫秒 |
| **影响范围** | Android 对话页（`ChatUnreadBackBadge`），iOS 的 New Replies 计算（`shownUnseenReplies`、列表过滤） |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

对话页返回按钮旁有一个角标，显示"其他对话有几条新回复"。Android 上它这样算要隐藏的军团子对话：

```kotlin
app.threads.mapNotNullTo(HashSet()) { if (app.shouldSuppressLeadChildUnread(it.id)) it.id else null }
```

而 `shouldSuppressLeadChildUnread(id)` → `isLeadChildThread(id)` 又是：

```kotlin
id in leadChildIds || threads.any { it.id == id && it.leadParentId != null }
```

对每个对话都把整个 `threads` 再扫一遍，是 O(n²)。而且每次都读 `leadChildIds`、`threads` 这两个 snapshot state，2000 个对话就是几百万次状态读取。这段代码直接写在 composable 里，没有 `remember`，对话页每次组合都要重算一遍，包括点开对话的那一帧。

iOS 的写法一样（`isLeadChildThread` 用 `threads.first(where:)`），但调用方先判断了"有未读"，代价是"未读数 × 对话数"，比 Android 轻，原理相同。

## 发现过程

mac2 的 Pixel 9 / API 35 模拟器上，用 `ALMA_DEV_SCREEN=threadlist` 灌 2000 个对话，并给其中 12 个灌入长对话。系统自带的 `simpleperf`（`-e cpu-clock -g`）采样 5 次打开和返回，再按 R8 mapping 还原符号，统计主线程各帧的占比。

| | 主线程采样 | `ChatView` 合计 | `AppModel.getLeadChildIds`（最深的 app 帧） |
|------|------|------|------|
| 修复前 | 1177 | 27.3% | 21.6% |
| 修复后 | 940 | 7.7% | 不再出现 |

修复后剩下的是 Compose 第一次组合、测量消息列表和绘制（haze 模糊、display list），没有再看到 app 自己的异常热点。

## 修复

- 新增重载 `shouldSuppressLeadChildUnread(thread)`（Android 和 iOS）：手里已经有 `ChatThread` 时，直接看 `thread.leadParentId` 和 `leadChildIds`，不再在列表里查找，遍历所有对话的地方保持线性。
- Android `ChatUnreadBackBadge`：整个计算放进 `remember(threadId, threads, show, kids, approvals, questions, unseen)`，只在这些输入变化时重算，不再每次组合都算；写法和列表页 `suppressedLeadIds` 一致。
- iOS `shownUnseenReplies`、`ThreadsView` 的两处过滤改用新重载。

## 验证

- iOS（mac1，iPhone 17 Pro / iOS 27.2 模拟器）：`NewRepliesTests`（含 `testLeadChildHiddenFromUnreadByDefaultWithOptInAndNeedsYouException`，覆盖 metadata 子对话和 `leadChildIds` 子对话两种）、`ThreadCacheTests`、`ThreadNavigationCostTests` 全部通过。
- Android（mac2）：`me.yetone.alma.chat.*` / `threads.*` / `app.*` 单测与 `assembleDebug` 通过（`ChatFlatListTest` 一条断言在 origin/main 上同样失败，与本次无关）；上面的 simpleperf 对比。

## 教训

- "对每个元素调用一个按 id 查询的辅助函数"很容易写成 O(n²)：辅助函数里只要有一次 `threads.any` / `first(where:)` 就是。遍历时手里有对象，就传对象。
- composable 里对整个列表的计算必须 `remember`，并且把用到的状态列为 key；列表页早就这样写了，对话页的角标漏了。
- 模拟器在负载高的机器上测帧间隔噪声太大；`simpleperf` 采样看比例，不受负载影响，更适合找热点。
