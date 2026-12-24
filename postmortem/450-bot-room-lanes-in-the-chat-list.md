# 450: Bot 群聊的内部线程「Room lane · …」出现在最近对话里

日期：2026-12-24 · 平台：iOS、Android（服务端和桌面端一并加固）· 报告：yetone「这种 thread 不应该显示出来」

## 现象

手机「最近 → 对话」第一行是 `Room lane · Product Mana…`。点开是这个 Bot 在群里思考时用的内部上下文，不是用户的对话。

## 背景

从 0.4.3004 起，群里的每个 Bot 都在自己的隐藏线程（lane）里思考，标题是 `Room lane · <bot> · <room>`，metadata 是 `{teamChannel: true, botLane: {botId, roomThreadId}}`。`GET /api/threads` 靠 `teamChannel` 把它排除了，所以冷启动拉列表时看不到它。

## 根因

1. **手机端只拦了一半事件。** iOS 和 Android 的 `teamChannel` 判断都写成 `type == "thread_created" && …`，`thread_updated` 直接 upsert。lane 每跑一轮都会更新，于是第一次更新就进了列表。
2. **服务端照样广播。** lane 的 `thread_created`、`thread_updated`、`thread_generating`、`title_generated` 和消息事件都发给了所有客户端，能不能藏住全看客户端自觉。
3. **「隐藏」只是顺带的。** 各处查询靠 `teamChannel` 排除 lane，没有这个判断的查询（标题搜索、消息搜索、引用、项目线程数、自动归档等）就会带出来。

## 修复

**服务端（`server-go/internal/botlane`、`threads/hidden.go`）**

- lane 的事件不再发给客户端，两条出口都拦：Node 休眠时的 `localBroadcast`，Node 醒着时的 `onUpstream`。连接时的快照也去掉 lane 的 id。
- 拦截放在 `OnBroadcast` **之后**：群聊调度靠这条内部总线知道 lane 的一轮跑完了，拦早了群聊会卡死。
- `thread_deleted` 照常放行，已经漏进旧客户端的 lane 可以被清掉。
- lane 里的提问和工具审批挂到它所在的群上显示，不会丢。
- 列表、标题搜索、消息搜索、引用、最近对话、项目线程数、自动归档、按标题批量删除都明确排除 `botLane`，不再只靠 `teamChannel`。Node 侧用 `electron/bot-lane.ts` 做同样的事。

**客户端（兜底，连着旧服务端也不会漏）**

- iOS、Android：`ChatThread.isHidden`（有 `botLane`，或 `teamChannel` 为真）。`AppModel.threads` 的每个入口（磁盘缓存、首次拉取、刷新、`upsert`）都过滤；已经漏进来的行在下一次事件时移除。侧边栏、搜索、⌘K、New Replies、Background 都读这一份。
- 桌面：`neverListed` 让这类线程不进 `a.threads`；侧边栏的未读点不再为列表里没有的线程亮起。

## 教训

- 过滤条件不要挂在某一种事件上。`thread_created` 和 `thread_updated` 最后都是 upsert，判断要放在 upsert 里。
- 新增一种内部线程时，要在源头定义「它不对外」：先拦广播，再查所有返回线程的查询。只给它一个“恰好会被过滤”的标记不够。
- `teamChannel` 按 JS 的真假判断，`false`、`0`、`""` 都不算。

## 测试

- 服务端：`threads/hidden_test.go`、`server/roomlane_hidden_test.go`、`threadshttp/hiddenlane_test.go`、`botlane/botlane_test.go`，群聊并发测试 `internal/bots`（`-race`）。
- 客户端：`HiddenThreadTests`（iOS）、`HiddenThreadTest`（Android）、`TestRoomLaneIsInNoList`（桌面）。
- Node：`bot-lane.test.ts`、`database-sqlite.threadSearchScope.etest.ts`。
