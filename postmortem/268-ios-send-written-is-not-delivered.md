# Postmortem: 手机端「实机测试仍不渲染 message」——写进隧道 ≠ 送到 Mac

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-268 |
| **严重级别** | P1 - 严重（发出的消息静默丢失，页面只剩气泡和打字点） |
| **影响范围** | iOS 原生端（`ios-native/`）通过 relay 连接的所有用户，尤其是回前台/切网后的第一条消息 |
| **发生时间** | 2026-09-21 05:xx 用户在 TestFlight 1.8 上继续报告「实机测试，仍然不渲染 message」 |
| **修复 Commits** | 4739036b |
| **前序** | PM-266（两台桌面端争抢配对）、PM-267（隧道活性 + 即时气泡） |

## 现象

1.8 修了「隧道死了不知道」和「气泡晚出」，用户实机仍看到：发送后自己的消息在，
之后什么都不来；或者退出再进才看到消息和回复。

## 复现（模拟器 + 用户真实后端，同一 relay 配对）

在已连接的线程里输入文字，`POST /api/mobile-relay/reconnect` 让桌面端重连
（等价于 Mac 端任何一次断线），紧接着点发送：

```
05:36:12.728 chat   send: generate_response sent after 0.016s   ← 客户端认为发出去了
05:36:12.759 relay  tunnel receive failed … Socket is not connected
05:36:12.759 relay  tunnel teardown: dropping 0 requests, 0 pending opens, 2 sockets
05:36:15.256 socket threads socket connected
05:36:17.324 chat   fetch … ok: snapshot=4 merged=5              ← 服务端仍是 4 条
```

第二次复现更狠：`sent after 0.06s` 的时间戳在 `tunnel teardown` **之后** 36 ms，
写死 socket 也不抛错。服务端 `GET /api/threads/:id` 证实用户消息从未落库。
UI：气泡在、打字点在、`isGenerating` 卡 true，直到重连后的 resync 把它清成 false，
然后就是一片空白——没有错误行，没有 Retry。

## 根因

1. **「写入成功」被当成「送达」。** `ThreadSocket.send` → `BackendSocket.send` 只是把帧
   编码进隧道 WebSocket；隧道正在死（或几十毫秒后死）时写入不报错。PM-267 的心跳
   只保证 *之后* 发现死链，保证不了 *这一帧* 的命运。而 `generate_response` 是一次性
   的：客户端没有任何「Mac 收到了」的凭证，也没有重发。
2. **没有 socket 时立刻抛错。** 隧道 teardown 到 `ThreadSocket` 重拨成功之间有 1–4 s
   （回前台 pong 超时后最多再 +10 s）；这窗口里发送直接 `notConnected`。
3. **失败即删气泡，Retry 是空操作。** `ThreadModel.send` 失败路径 `messages.removeAll`
   + `lastError`，但 `retryLast()` 在空线程（无 assistant、非 draft 创建失败）什么都不做。
   用户看到的就是「消息没了，点 Retry 没反应」。
4. **视图可能与事件路由脱钩。** `ChatView.onDisappear → releaseThreadModel(id)` 按 id
   清注册表；同一线程若出现第二个视图实例（SwiftUI 会重建 destination），先出现的
   那个的 disappear 会把后者的模型从路由表踢掉，此后 `message_added/delta` 无人接收，
   只有退出再进才重新注册——正是「退出来再进去才看到」。sheet 实测不触发，但
   无法排除其它路径，且修法零成本。
5. 真机没有任何日志出口：os_log 需要连 Mac 开 Console。1.8 的判断全靠猜。

## 修复（4739036b，TestFlight 1.9）

`ios-native/Alma/Chat/ThreadModel.swift`
- 发送写入后进 `unacked[optimisticId]`；服务端 `message_added` 带回同一 `metadata.optimisticId`
  即 `acknowledge`。任何 `fetch()` 成功后 `settleUnacked`：快照里没有它、本地还是乐观行
  → 删旧气泡重新 `send()`（复现日志：teardown 后 4.2 s 自动重发，Mac 0.7 s 内 ack）。
- 15 s 无 ack 的看门狗主动 `fetch()` 校验。
- 所有失败路径统一 `fail()`：气泡保留 + `pendingSend`，`retryLast()` 真重发。
- `hasPendingWork`（生成中 / 未 ack / 待重发）替代 `isGenerating` 作为「不可释放」条件。

`ios-native/Alma/Networking/ThreadSocket.swift`
- `send` 无 socket 时 `waitConnected(timeout: 30s)`（continuation 在 `setConnected(true)`
  统一唤醒，`stop()` 统一失败），不再当场抛错。

`ios-native/Alma/App/AppModel.swift` / `Chat/ChatView.swift`
- `attach(model)` 在 `onAppear` 重新占位；`releaseThreadModel(model)` 只在注册表里
  仍是同一实例时才清。`sync_connected` 的 resync 按实例去重（draft id + 真 id 指向同一模型）。

`ios-native/Alma/Support/Log.swift` + `Settings/ConnectionLogView.swift`
- `LogChannel` 同时写 os_log 与 600 行环形缓冲；Settings → About → Connection log
  可看可复制。下次用户说「不渲染」，让他把这页复制过来。

## 验证

- 模拟器 Debug 构建，两次强制重连发送（既有线程 / 新 draft 线程）均自动重发并渲染回复，
  服务端各只有一条用户行（无重复）。
- 正常路径（不断线）行为不变：`sent after 0.01s` → `acknowledged` 0.7 s。

## 教训

- 一次性帧必须有回执或幂等重发；「写入没抛错」在任何隧道/代理后面都不是证据。
- 失败路径不许删用户输入；Retry 必须真的能重做那件事。
- 按 id 释放共享对象是竞态温床，按实例释放。
- 真机问题第一步是给用户一个日志出口，否则每一版都是盲修。
