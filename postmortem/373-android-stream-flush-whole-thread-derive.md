# Postmortem: Android 流式输出每次刷新都把整段对话的派生数据重算一遍（PM-372 续）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-373（接 PM-331、PM-371、PM-372） |
| **严重级别** | P2：长的 agent 对话在回复流式输出时，120 Hz 机型上滑动掉帧 |
| **影响范围** | Android 聊天页；对话越长、工具调用越多越重 |
| **来源** | `/loop` 目标："手机版丝滑流畅跟手无卡顿，流畅度到达 120 帧"，2026-12-21 代码审计 |

## 根因

`ThreadModel` 每 33 ms 把累积的增量刷进 `messages`（`DELTA_COALESCE_MS`），只换掉最后一条，其余元素还是原来的对象。但 `ChatView` 里六个派生值都以 `remember(messages)` 为键：

- `RowKeys.of(messages)`
- `TurnFold.turns(messages, generating)`：对**每条回复**跑 `groupedParts` + `foldedActivity`，即把整段对话的每个工具调用重新分组
- `RecoveryMessage.repeats`、`CompactionInline.place`、`SteeringDeliveryState.states`
- `holdsWidget`：扫一遍每条消息的每个 part

列表一换，六个全部失效重算。几百条消息、上千个工具调用的 agent 对话里，每秒约 30 次在主线程上整段扫描，和滚动抢 8.33 ms 的帧预算。

iOS 早在 `ChatCollectionView.refreshDerivedMetadata` 里按“结构签名”区分了：结构不变时只增量更新正在流式输出的那一轮。Android 这边没有跟上。

## 修复

新增 `chat/ChatDerived.kt`，替代这六个 `remember`：

- `tailOnly(old, new)`：两份列表等长，除最后一条外逐个是同一对象（引用相等），最后一条前后都是同一条 assistant（id、send key 不变，且不是压缩标记）。这正是一次流式刷新会产生的变化。
- 是流式刷新时：`rowKeys`、`recoveryRepeats`、`compactions`、`steerStates` 直接沿用；`folds` 只对最后一个用户消息起的那一轮重算（`TurnFold.turns(subList(u, size))`），结果没变就连 map 本身也沿用；`holdsWidget` = 前面各条有没有组件（全量时记下）|| 最后一条有没有。
- 其他情况（新消息、编辑、`isGenerating` 变化、个人聊天切换）：全量重算。

## 验证

- `ChatDerivedTest`（mac2）：
  - 模拟五次流式刷新（思考、工具输入中、工具、思考、文本），每一步增量结果都和全新 `ChatDerived` 的全量结果逐项相等，`rowKeys` 是同一个对象；
  - 回合结束（`generating` 变为 false）、中间某条被改、新增一行或最后一条是用户消息，都走全量。
- `RowKeysTest` 的源码断言改为检查 `ChatView` 用 `derived.rowKeys`、`ChatDerived` 里调用 `RowKeys.of(messages)`。
- 一并跑过 `CompactionInlineTest`、`RecoveryMessageTest`、`SteeringDeliveryTest`、`TurnStatusCapsulesTest`，全部通过。

## 教训

- `remember(list)` 以整份列表为键，流式输出时等于每次刷新都失效。高频变化的列表上，派生值要问“这次变的是哪一部分”，只重算受影响的部分。
- iOS 上已经做过的增量化，Android 要同一轮对照着查（PM-372 教训的再一次）。
