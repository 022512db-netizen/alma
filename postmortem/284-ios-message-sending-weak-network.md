# Postmortem: iOS消息发送在弱网下的持久化与重连

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-284 |
| **严重级别** | P2 - 中等（弱网可靠性缺陷，可能导致消息发送失败或丢失） |
| **影响范围** | iOS 客户端 Alma 在弱网、慢上行或断网期间发送消息的用户；发送大图片/附件的用户受影响更明显 |
| **发生时间** | 2026-10-06 17:10 ~ 18:01（修复时间窗口） |
| **持续时间** | 约 51 分钟（首个修复 commit 到第二个修复 commit） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立但都集中在“弱网/断网下消息发送不可靠”的用户报告：

1. **Discord 用户 Margma 报告**：在慢上行链路中发送一张大图片时，App 持续显示 `"reconnecting"`，消息始终无法送达。根因是 `URLSessionWebSocketTask.send` 在帧写入缓冲区后即返回，而心跳 ping 被排在该大图片帧之后；超过 10 秒未收到 pong 后，隧道被误判为死亡并在上传中途被拆除。随后未确认发送的消息又无上限地自动重发，再次触发同样问题，形成“发送大图 → 隧道拆除 → 自动重发 → 再次拆除”的无限循环。

2. **Discord DM 用户 Been 报告**：在链路断开期间发送消息，随后 App 被 iOS 在后台杀死，已发送的消息直接消失。根因是发送后 composer 立即清空，消息副本只存在于内存中；直到 Mac 回显确认之前没有持久化，经过约 10 分钟断网后 iOS 后台杀死 App，内存状态丢失。

该问题直接导致用户在弱网/断网环境下消息发送失败、消息丢失，并造成不必要的带宽与电量消耗。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-06 17:10 | fix(ios): 慢上行大文件上传不再无限循环 `"reconnecting"`（Discord: Margma） | `43066f51` |
| 2026-10-06 18:01 | fix(ios): 链路断开期间发送的消息在 App 被杀后可恢复；版本 1.59（Discord DM: Been） | `7e476997` |

## 根因分析

### 核心问题：发送链路对慢速链路和进程生命周期假设过于乐观

系统在多个层面将“链路繁忙”误判为“链路死亡”，并假设 App 在消息确认前不会被操作系统杀死。具体分解为以下三个问题。

---

### 问题 1：心跳保活未区分“大帧在途”与“隧道真正死亡”

**文件**: `ios-native/Alma/Relay/RelayTunnel.swift`

**问题**：

`URLSessionWebSocketTask.send` 在帧被内核/网络栈缓冲后即返回，并不代表数据已经真正写入链路。当用户发送一张 4000×3000 的大图时，图片帧可能高达数 MB。在 12KB/s 的慢上行链路中，图片帧需要几十秒才能排空。此时心跳 ping 被排在该大帧后面，无法在 10 秒内得到 pong 响应。旧逻辑直接判定隧道死亡并拆除隧道，导致上传中断。

旧代码：

```swift
// 旧版 heartbeat
let alive = await Self.ping(task, timeout: Self.pongTimeout)
guard !Task.isCancelled, await self.epoch == myEpoch else { return }
if !alive {
    await self.fail("Relay tunnel unresponsive")
    return
}
```

旧版发送逻辑也没有记录“大帧刚发出”的状态：

```swift
let sealed = try stream.seal(plaintext)
sendStream = stream
try await task.send(.data(sealed))
```

**修复**：

新增两个状态：

```swift
/// When the last big frame was handed to the socket.
private var lastBulkSend: ContinuousClock.Instant?
/// Last time a frame arrived from the relay.
private var lastProgress = ContinuousClock.now
```

新增两个阈值：

```swift
static let sendGrace: Duration = .seconds(120)
static let bulkFrameBytes = 64 * 1024
```

在收到任何帧时记录进度：

```swift
await self.noteProgress()
```

心跳超时后不再无条件拆除隧道，而是判断“是否忙碌”：

```swift
if !alive, await self.isBusy(since: pinged) {
    Log.relay.info("heartbeat pong late while a send is in flight; keeping the tunnel")
    continue
}
```

`isBusy` 的判断逻辑：

```swift
private func isBusy(since pinged: ContinuousClock.Instant) -> Bool {
    if lastProgress >= pinged { return true }
    guard let lastBulkSend else { return false }
    return ContinuousClock.now - lastBulkSend < Self.sendGrace
}
```

发送大帧时记录：

```swift
if sealed.count >= Self.bulkFrameBytes { lastBulkSend = .now }
```

这样，即使 ping 因大帧排队而超时，只要最近的帧仍在 120 秒发送窗口内，隧道就不会被误拆。

---

### 问题 2：未确认消息自动重发无上限，形成失败循环

**文件**: `ios-native/Alma/Chat/ThreadModel.swift`

**问题**：

旧 `settleUnacked` 在发现消息未被 Mac 确认后，会立即删除本地消息并重新发送。每次重发都会再次触发大图片上传，并可能再次导致隧道误判死亡，然后再次重发，形成无限循环。

旧代码：

```swift
Log.chat.error("send \(id) never reached the Mac; resending")
unacked[id] = nil
ackWatches.removeValue(forKey: id)?.cancel()
messages.removeAll { $0.id == id }
await send(text: p.text, files: p.files)
```

**修复**：

给每个 `PendingSend` 增加 `attempt` 字段：

```swift
var attempt = 0
```

并设置自动重发上限：

```swift
/// Automatic resends per message before the bubble waits for Retry.
/// Unbounded, a send that kills the tunnel (a photo on a slow uplink)
/// resent itself forever while the app showed "reconnecting".
private static let maxAutoResends = 2
```

在重发前检查次数：

```swift
guard p.attempt < Self.maxAutoResends else {
    Log.chat.error("send \(id) never reached the Mac after \(p.attempt) resends; waiting for Retry")
    pendingSend = p
    isGenerating = false
    lastError = "Your message didn't reach your Mac."
    continue
}
Log.chat.error("send \(id) never reached the Mac; resending")
messages.removeAll { $0.id == id }
await send(text: p.text, files: p.files, attempt: p.attempt + 1)
```

因此同一条消息最多自动重发 2 次，之后转为 `pendingSend`，等待用户手动点击 `Retry`。

---

### 问题 3：发送后的消息仅保存在内存，App 被杀后消息丢失

**文件**: `ios-native/Alma/Chat/SendOutbox.swift`（新增）、`ios-native/Alma/Chat/ThreadModel.swift`

**问题**：

发送消息时，composer 立即清空，消息文本仅存在于 `PendingSend` 和 `unacked` 等内存结构中。如果 App 在断开期间被 iOS 后台杀死，这些内存数据就全部丢失。用户看到的现象是：消息明明已经发送，重启后却找不到。

旧发送链路没有持久化步骤：

```swift
Log.chat.info("send: thread ready after \(Date().timeIntervalSince(t0).secs)")
guard let socket = app.socket else {
    Log.chat.error("send: no thread socket")
    fail(RelayError.notConnected.localizedDescription)
    ...
}
```

确认消息时也没有清理持久化数据的概念：

```swift
private func acknowledge(_ optimisticId: String) {
    guard unacked.removeValue(forKey: optimisticId) != nil else { return }
    ackWatches.removeValue(forKey: optimisticId)?.cancel()
    Log.chat.info("send acknowledged \(optimisticId)")
}
```

**修复**：

新增 `SendOutbox`，使用 `UserDefaults` 持久化未确认文本消息：

```swift
enum SendOutbox {
    struct Entry: Codable, Equatable {
        let id: String
        let text: String
        let at: Date
    }

    private static let key = "chat.outbox"
    /// Older than this, an unsent message is stale enough to drop.
    private static let maxAge: TimeInterval = 7 * 24 * 3600

    static func entries(_ threadId: String) -> [Entry] { ... }
    static func put(_ threadId: String, id: String, text: String) { ... }
    static func remove(_ threadId: String, id: String) { ... }
}
```

发送时在进入 socket 发送前先写盘：

```swift
Log.chat.info("send: thread ready after \(Date().timeIntervalSince(t0).secs)")
// From here the text is kept on disk until the Mac acknowledges it.
if let optimisticId { SendOutbox.put(threadId, id: optimisticId, text: text) }
guard let socket = app.socket else {
```

确认后删除：

```swift
private func acknowledge(_ optimisticId: String) {
    SendOutbox.remove(threadId, id: optimisticId)
    guard unacked.removeValue(forKey: optimisticId) != nil else { return }
    ackWatches.removeValue(forKey: optimisticId)?.cancel()
    Log.chat.info("send acknowledged \(optimisticId)")
}
```

首次加载线程时恢复未被 Mac 收到的消息：

```swift
private func restoreOutbox(snapshot: [ChatMessage]) {
    let landed = Set(snapshot.compactMap(\.metadata.optimisticId))
    for e in SendOutbox.entries(threadId) {
        if landed.contains(e.id) {
            SendOutbox.remove(threadId, id: e.id)
            continue
        }
        guard unacked[e.id] == nil, pendingSend?.optimisticId != e.id,
              !messages.contains(where: { $0.id == e.id }) else { continue }
        Log.chat.error("send \(e.id) restored from the outbox: never reached the Mac")
        ledger.merge(ChatMessage(optimisticId: e.id, threadId: threadId, text: e.text, files: []), into: &messages)
        pendingSend = PendingSend(optimisticId: e.id, text: e.text, files: [], attempt: Self.maxAutoResends)
        lastError = "Your message didn't reach your Mac."
    }
}
```

恢复后的消息不会自动重发，而是显示为未发送气泡，并提示用户手动 `Retry`。

## 复现步骤

### 场景一：慢上行大图片发送

1. 在 iOS 模拟器中配置网络带宽为 12KB/s，模拟慢上行链路。
2. 启动 App，附加一张 4000×3000 图片并发送。
3. 修复前：隧道屡次被拆除，App 反复显示 `"reconnecting"`，消息发送无法完成。
4. 修复后：图片约 36 秒内送达，无隧道拆除。

### 场景二：断网发送后 App 被杀

1. 在模拟器中使用黑洞代理模拟链路完全断开。
2. 在断开期间发送一条文本消息。
3. 将 App 切到后台并模拟系统杀死进程。
4. 重新启动 App。
5. 修复前：消息消失，无法找回。
6. 修复后：消息以未发送气泡恢复，并提示 `"Your message didn't reach your Mac."`，可点击 `Retry` 重发。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `43066f51` | 慢上行大文件上传不再无限循环 `"reconnecting"`；心跳区分“忙碌”与“死亡”；自动重发上限为 2 次 |
| `7e476997` | 新增持久化 `SendOutbox`；断网期间发送的文本消息在 App 被杀后可恢复；版本 1.59 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **消息发送失败** | 高 | 慢上行/弱网发送大图片时，App 无限显示 `"reconnecting"`，消息始终无法送达 |
| **消息丢失** | 高 | 断网期间发送消息且 App 被后台杀死后，已发送文本消息完全消失 |
| **带宽与电量浪费** | 中 | 大图片帧被无上限自动重发，消耗额外带宽与设备电量 |
| **用户困惑** | 中 | 发送状态不可预期：消息可能消失、卡在重连、或需要手动 Retry |
| **附件恢复缺口** | 中 | 新的 `SendOutbox` 目前仅持久化文本，附件在 App 被杀后仍无法恢复 |

## 经验教训

### 1. 长连接心跳必须区分“链路忙”和“链路死”

慢速链路上，大帧发送可能远超心跳超时阈值。仅凭一次 ping 超时就拆除隧道，会把正在传输数据的健康链路误判为死亡。

**行动项**: 审查所有基于固定超时的长连接保活逻辑，引入 `lastProgress` 与发送宽限期（`sendGrace`）等机制。

### 2. 自动重试必须有硬性上限

无限重试不能解决底层链路问题，反而会加剧拥塞，导致“上传失败 → 重传 → 继续失败”的恶性循环。

**行动项**: 为所有自动重试路径设置最大次数，超过后转入人工 `Retry`，并向用户展示明确错误状态。

### 3. 用户显式输入的发送内容必须落盘

任何用户已发送但尚未被对端确认的数据，都不能只存在于内存中。移动操作系统可能在任意时刻杀死后台 App。

**行动项**: 对用户生成数据采用“先持久化，再发送，确认后清理”的模式；未来将 `SendOutbox` 扩展至附件。

## 预防措施

### 短期

- [ ] 增加 12KB/s 慢上行模拟测试，覆盖大图片发送与隧道保活
- [ ] 增加断网发送、杀进程、重启恢复的集成测试
- [ ] 审查 `RelayTunnel` 中所有心跳、超时和重连分支
- [ ] 在 `isBusy` 决策路径中增加日志，便于在线诊断误判

### 长期

- [ ] 将 `SendOutbox` 扩展为支持附件的持久化 outbox
- [ ] 统一重试策略为：有限次数 + 指数退避 + 用户可感知状态
- [ ] 采用更强的消息确认机制，不单靠 Mac echo
- [ ] 建立弱网/后台杀进程场景的 CI 回归测试套件

## 相关文档

- `ios-native/Alma/Relay/RelayTunnel.swift` - 隧道心跳、大帧发送宽限期、`isBusy` 判断
- `ios-native/Alma/Chat/ThreadModel.swift` - 发送 `attempt` 上限、`SendOutbox` 恢复、`settleUnacked`
- `ios-native/Alma/Chat/SendOutbox.swift` - 新增持久化发件箱
- `ios-native/Alma/Chat/ComposerView.swift` - Debug 自动发送测试入口
- `ios-native/Alma/Support/DevFlags.swift` - 新增 `autoSendText` 开发开关
- `ios-native/project.yml` - 版本号 1.58 → 1.59