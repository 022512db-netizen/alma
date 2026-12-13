# Postmortem: 手机上新建的代理聊天，首条消息在底部又出现一次

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-367 |
| **严重级别** | P1（反复出现；看起来像消息被发了两次） |
| **影响范围** | iOS / Android herdr 代理聊天，从“新建 chat”页面发出首条消息、过一会儿才打开这个 chat 的情况 |
| **发现时间** | 2026-12-13（截图：Claude Code 工作到 3:49，最上面是用户发的 X 链接，最下面工具调用之后又是同一条链接） |

## 现象

在手机上新建一个 Claude Code chat，发一条 X 链接。几分钟后打开这个 chat：顶部是那条链接，agent 的
工作过程之后、“工作中”条上面，又是一模一样的一条用户消息。

## 排查

- 会话 JSONL（`~/.claude/projects/…/2ce5e415….jsonl`）里这条消息只有一条（`type:user`）。
- `/api/herdr/chat?pane=hc:t13m` 和 `/ws/herdr/chat?from=0` 都只给出一条（同一个 id），`queued` 为空。
- 所以重复只能来自客户端自己画的“已发送”气泡（`AgentChatModel.sending`）。

## 根因

新建 chat 页（`WorktreeCreatingView` → `newAgentTabAndPrompt`）在 agent 启动、首条消息送达后，往一个新建的
`AgentChatModel` 里放一个“已发送”气泡（`chat.sent(chat.send(prompt))`），等 transcript 里出现这条消息时撤掉。

撤掉有两条路：

1. 流式（`upsert` → `arrived`）：只在 chat 打开、跟着 transcript 时生效。
2. 整页（`replace(with:)`）：**只拿页面最后 20 行里的用户消息去配对**。

用户发完就离开了新建页，chat 没在跟 transcript。几分钟后打开时，第一页有 57 行，首条消息在最上面，不在最后
20 行里 —— 配不上，气泡留在底部。之后只有 `sent()` 的 20 秒兜底计时器才会撤掉它，于是这段时间里同一条
消息出现两次。

“最后 20 行”本来是为了不让一条“继续”配到很早以前另一条“继续”上，但它用行数近似“发送之后”，agent 一忙
起来（一轮几十个工具调用）就不成立了。

## 修复

`ios-native/Alma/Agents/AgentsModel.swift`、`android-native/.../agents/AgentsModel.kt`：

- 发送时记下 chat 当时持有的最后一行（`sentAfter[sendingId]`）。
- 整页进来时（`AgentChatModel.unmatched` / `herdrUnmatchedSends`），一个已发送气泡只跟**那一行之后**的同文字
  用户消息配对；chat 当时什么都没有、或者新页面已经不含那一行（页面从它之后开始），就在整页里找。
  每条用户消息只抵一个气泡（连发两次“go on”，页面里有一条就只撤一个）。
- 不再限制最后 20 行。

Desktop（`desktop-native/internal/herdr/chat_sending.go`）数的是最后 20 条**用户消息**而不是 20 行，新 chat 的首条
消息总在范围内，不受影响。

## 测试

- iOS `AgentChatSendingTests`：`testAChatOpenedLateTakesTheFirstMessageAtTheTopOfItsPage`（消息在 41 行页面顶部，
  hold 设成 60s，气泡必须在页面到达时就撤掉）、`testAPageMatchesOnlyAfterWhatTheChatHeldAtTheSend`、
  `testEachUserMessageStandsForOneSend`。
- Android `HerdrUnmatchedSendsTest`：同样三种情况。

## 教训

- 用“最后 N 行”近似“这次发送之后”是错的：行数随 agent 的工作量变化。要表达“之后”，就记下发送时的位置。
- 出现“同一条消息两次”时，先分别查源文件、服务端分页、服务端流，确定是哪一层多出来的，再动手。
