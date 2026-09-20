# Postmortem: 手机端「有些 thread 不显示消息」「新 thread 发送后看不到，退出再进才有」

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-267 |
| **严重级别** | P1 - 严重（打开线程转圈不止；发出的消息像丢了） |
| **影响范围** | iOS 原生端（`ios-native/`）通过 relay 连接的所有用户，尤其是锁屏/切网后回到 App 的场景 |
| **发生时间** | 2026-09-21 04:xx 用户在 TestFlight 1.7 上报告 |
| **修复 Commits** | 6be51086 |

## 现象

1. 列表能刷出来，但打开某些线程只有一个 ProgressView，永远不结束；退出再进才有。
2. 在新聊天里发送：composer 立即清空，但气泡不出现；退出再进才看到消息和回复。

## 根因

三个问题叠在同一条路径上，PM-266 修的是「两台桌面端争抢配对」，这次是**单机也会发生**的：

1. **手机这一腿没有任何活性证明。** `RelayTunnel` 只在握手时判定 `.ready`，之后由 relay-server 每 30 s ping *桌面端*，Cloudflare DO 休眠时自动代答；手机侧的 URLSession WebSocket 谁都不 ping。iPhone 锁屏/切 Wi-Fi 到蜂窝后 TCP 静默死亡，`state` 仍是 `.ready`，`request()`/`openSocket()` 看到 ready 就直接往死路径上写。
2. **隧道内 HTTP 与 socket-open 没有超时。** `GET /api/threads/:id` 的 `hres` 头永远不来，`fetch()` 永远 await，`loaded` 永远 false → 转圈到天荒地老。而退出再进等于新建 `ThreadModel` + 新请求，若此时 `ThreadSocket` 的重拨已经把隧道重建好了，就「好了」。
3. **发送先等线程创建再放气泡。** `ThreadModel.send` 先 `await ensureCreated()`（一次隧道 HTTP），再 merge 乐观消息；composer 却已清空。隧道稍慢就成了「消息不见了」。

模拟器无法复现死 TCP（后台 75 s 回前台 3 s 内重连），所以 1 与 2 只能按机制修，靠真机日志验证。

## 修复

`ios-native/Alma/Relay/RelayTunnel.swift`
- `markReady()` 起一个按 epoch 隔离的心跳：每 20 s `sendPing`，10 s 内无 pong 即 `fail("Relay tunnel unresponsive")` → teardown → `ThreadSocket` 重拨。
- `checkAlive()`：`AppModel.resume()`（scenePhase active）先 5 s ping 一次再 `bootstrap()`。
- ping 的 completion 在死路径上**可能永远不回调**，所以用 `PingResult`（NSLock）每 100 ms 轮询，而不是 await 回调。
- `request()` 45 s 内没等到 `hres` 头 → `RelayError.upstream("The Mac did not respond in time")`；`openSocket()` 同理。

`ios-native/Alma/Chat/ThreadModel.swift`
- 乐观气泡、`isGenerating`、`sendTick` 全部在 `ensureCreated()` 之前落地；创建失败保留气泡并记 `pendingDraftSend`，Retry 重发。

`ios-native/Alma/Support/Log.swift`
- os_log（subsystem `me.yetone.alma`，category relay/socket/chat/app）。真机可用 Console.app 直接读。

## 教训

- 「.ready 但没人 ping 的长连接」等于没有连接状态。任何 relay 腿都要双向心跳，而且要按 epoch 隔离，否则重连后旧心跳会误杀新隧道。
- 隧道里的每个请求必须有上限。没有超时的 await 在 UI 上就是永久 spinner。
- 用户可见的回执（气泡）永远先于网络。composer 清空与气泡出现必须同一帧。
- 模拟器验证不了真机网络失效；这类修复要配日志上真机。
