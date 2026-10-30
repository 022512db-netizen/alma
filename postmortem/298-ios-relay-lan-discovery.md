# Postmortem: iOS 中继与局域网发现及 VPN 兼容性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-298 |
| **严重级别** | P1 - 高（功能退化，无法建立局域网直连，长期回退中继） |
| **影响范围** | 所有使用 iOS 端 Alma 并依赖 LAN Direct 直连 Mac 的用户；尤其是 Mac 重启 / Alma 升级后，或手机运行 Surge、Clash、WireGuard 等 VPN 应用时 |
| **发生时间** | 2026-10-30 |
| **持续时间** | 约 1 分钟（两个修复提交的提交间隔，17:30:04 - 17:31:22） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 端的 Alma 局域网直连（LAN Direct）能力在两个典型场景下会退化到中继（Relay）：

1. **Mac 重启或 Alma 升级后无法自动回到直连**：Mac 重启时原有直连链路断开。iPhone 重拨时会在 Mac 的 LAN 服务恢复之前探测局域网；探测失败后回退中继。此后，尽管 Mac 已经恢复，后台的直连升级检查却只在“隧道完全空闲”的瞬间执行一次（ready 后每 60 秒一次）。若检查瞬间有请求在处理，或大帧仍在发送，检查就会被跳过。结果手机可能一直停留在中继，直到用户重新启动 App。

2. **手机运行 VPN（Surge、Clash、WireGuard 等）时，直连永远不会被尝试**：系统 Network framework 在 VPN 运行时将路径上的活动接口报告为 `.other` 隧道接口，而底层 Wi-Fi 仍然存在。旧逻辑只把 `path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet)` 当作“在局域网”，因此即使手机和 Mac 处于同一 Wi-Fi，也会被判定为非本地网络，所有流量全部走中继。

用户可感知的影响包括：
- 本应走局域网的连接长时间走中继，延迟增加；
- 中继流量增加，带宽消耗上升；
- Mac 与 iPhone 在同一局域网时也无法建立点对点直连；
- VPN 场景下，即使 VPN 允许局域网访问，也无法使用 LAN Direct。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-30 17:30:04 | 提交修复：中继回退后重新探测局域网直连，加入 10/20/30 秒快速重试、空闲切换窗口等待、前台恢复触发。 | `707009e6` |
| 2026-10-30 17:31:22 | 提交修复：将 VPN 隧道下的 Wi-Fi/以太网接口识别为本地网络，允许直连。 | `d6ff4843` |

## 根因分析

### 问题 1：回退中继后的直连升级检查被瞬时 busy 判断饿死

**文件**: `ios-native/Alma/Relay/RelayTunnel.swift`

**问题**：

`afterReady` 在 ready 后最多只等待 5 秒，然后调用 `tryDirect`。但 `tryDirect` 内部还要求此刻 `isIdle`，否则直接跳过。后续周期性的直连检查虽然每 60 秒执行一次，但同样要求执行瞬间 `isIdle`。

`isIdle` 的定义为：

```swift
httpCalls.isEmpty && pendingOpens.isEmpty && !uploading
```

其中 `uploading` 在发送大帧后的一段时间内会保持为 true。提交说明明确指出，过去“big frame in the last 120s”也被判定为 busy。这意味着只要隧道上有持续流量，或者刚刚发送过大帧，直连升级检查就会被反复跳过，手机永远留在了中继上。

**问题代码（修复前节选）**：

```swift
// While on the relay over Wi-Fi, how often to look for the Mac nearby.
static let lanUpgradeInterval: Duration = .seconds(60)

private func afterReady(epoch e: Int) async {
    await refreshLanCandidates()
    guard epoch == e, route == .relay else { return }

    // The sockets that just (re)dialled are still opening; let them land
    // so the first look isn't skipped as busy.
    for _ in 0..<5 where !isIdle {
        try? await Task.sleep(for: .seconds(1))
        guard epoch == e else { return }
    }

    await tryDirect(trigger: "ready")
    guard epoch == e, route == .relay else { return }

    lanUpgrade?.cancel()
    lanUpgrade = Task(priority: .utility) {
        while !Task.isCancelled {
            try? await Task.sleep(for: Self.lanUpgradeInterval)
            guard !Task.isCancelled, let self, await self.epoch == e else { return }
            await self.tryDirect(trigger: "periodic")
        }
    }
}

private func tryDirect(trigger: String) async {
    guard case .ready = state, route == .relay, !tryingDirect else { return }
    guard let net = network.current, net.local,
          let candidates = LanCandidateStore.load(code: code) else { return }

    guard isIdle else {
        Log.relay.debug("direct check (\(trigger)) skipped: requests in flight")
        return
    }

    tryingDirect = true
    defer { tryingDirect = false }
    // ...
}

private var isIdle: Bool {
    httpCalls.isEmpty && pendingOpens.isEmpty && !uploading
}
```

**修复**：

新的逻辑不再要求“探测前空闲”，而是先完成直连探测和握手；若直连可达，再进入 `waitForSwitchWindow`，在最多 15 秒内等待一个没有请求、没有 pending opens、且最近 5 秒内没有大帧发送的切换窗口。

回退中继后的检查节奏也改为：回退后 10 秒、20 秒、30 秒快速重试三次，之后才恢复为每 60 秒一次。此外，当 App 从后台回到前台时，也会主动触发一次直连检查。

**修复代码（修复后节选）**：

```swift
// While on the relay over Wi-Fi, when to look for the Mac nearby: soon
// after falling back (a Mac that is restarting answers again within
// seconds), then every `lanUpgradeInterval`.
static let lanUpgradeDelays: [Duration] = [.seconds(10), .seconds(20), .seconds(30)]
static let lanUpgradeInterval: Duration = .seconds(60)

// A direct road that answered waits this long for a moment with nothing
// mid-flight on the relay before this round gives up.
static let lanSwitchWait: Duration = .seconds(15)

// A big frame handed to the relay this recently may still be draining.
static let switchSendGrace: Duration = .seconds(5)

private func afterReady(epoch e: Int) async {
    await refreshLanCandidates()
    guard epoch == e, route == .relay else { return }

    await tryDirect(trigger: "ready")
    guard epoch == e, route == .relay else { return }

    lanUpgrade?.cancel()
    lanUpgrade = Task(priority: .utility) { [weak self] in
        var round = 0
        while !Task.isCancelled {
            let delays = Self.lanUpgradeDelays
            try? await Task.sleep(for: round < delays.count ? delays[round] : Self.lanUpgradeInterval)
            round += 1
            guard !Task.isCancelled, let self, await self.epoch == e else { return }
            await self.tryDirect(trigger: "periodic")
        }
    }
}

private func tryDirect(trigger: String) async {
    guard case .ready = state, route == .relay, !tryingDirect else { return }
    guard let net = network.current, net.local,
          let candidates = LanCandidateStore.load(code: code) else { return }

    tryingDirect = true
    defer { tryingDirect = false }
    let myEpoch = epoch

    // ... probe LAN candidate and handshake ...

    guard await waitForSwitchWindow(epoch: myEpoch) else {
        Log.relay.info("direct check (\(trigger)): reachable via \(host), but the tunnel stayed busy; staying on the relay for now")
        link.cancel()
        return
    }

    install(link)
}

private func waitForSwitchWindow(epoch myEpoch: Int) async -> Bool {
    let deadline = ContinuousClock.now + Self.lanSwitchWait
    while true {
        guard epoch == myEpoch, case .ready = state, route == .relay else { return false }
        if canSwitchRoute { return true }
        guard ContinuousClock.now < deadline else { return false }
        try? await Task.sleep(for: .milliseconds(200))
    }
}

private var canSwitchRoute: Bool {
    let draining = lastBulkSend.map { ContinuousClock.now - $0 < Self.switchSendGrace } ?? false
    return httpCalls.isEmpty && pendingOpens.isEmpty && !draining
}
```

同时在前台恢复逻辑中新增：

```swift
if route == .relay {
    Task(priority: .utility) { [weak self] in await self?.tryDirect(trigger: "resume") }
}
```

---

### 问题 2：VPN 隧道接口导致局域网判定为 false

**文件**: `ios-native/Alma/Relay/LanDirect.swift`

**问题**：

`NetworkSnapshot` 用于判断当前网络是否本地。旧实现只检查当前路径是否使用了 `.wifi` 或 `.wiredEthernet`：

```swift
local = satisfied && (path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet))
```

当手机运行 VPN 应用（Surge、Clash、WireGuard 等）时，Network framework 报告的活动路径会经过 VPN 的隧道接口，类型为 `.other`。此时即使底层 Wi-Fi 接口仍然存在，`path.usesInterfaceType(.wifi)` 也会返回 false，导致 `local` 被错误判定为 false。

结果是：手机明明和 Mac 在同一 Wi-Fi 下，A 也完全具备直连条件，但因为 VPN 的存在，LAN Direct 永远不被尝试，流量全部走中继。

**问题代码（修复前）**：

```swift
let satisfied = path.status == .satisfied
local = satisfied && (path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet))
let interfaces = path.availableInterfaces
    .filter { $0.type == .wifi || $0.type == .wiredEthernet }
    .map(\.name)
```

**修复**：

将“底层 LAN 接口存在”和“当前路径经过 LAN 接口”分开判断：

- `overLan`：当前路径直接使用了 Wi-Fi 或以太网。
- `tunnelOverLan`：当前路径使用了 `.other` 隧道接口，但 `availableInterfaces` 中仍然存在 Wi-Fi 或以太网接口。

只要满足其中一种情况，就认为当前网络仍是本地网络。蜂窝数据场景下，因为没有 Wi-Fi/以太网接口，`lanInterfaces` 为空，`tunnelOverLan` 为 false，因此仍然不会把蜂窝网络误判为局域网。

**修复代码（修复后）**：

```swift
let satisfied = path.status == .satisfied
let lanInterfaces = path.availableInterfaces.filter { $0.type == .wifi || $0.type == .wiredEthernet }
let overLan = path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet)
let tunnelOverLan = path.usesInterfaceType(.other) && !lanInterfaces.isEmpty
local = satisfied && (overLan || tunnelOverLan)
let interfaces = lanInterfaces.map(\.name)
```

这样，在 VPN 隧道下，只要底层 Wi-Fi 或以太网接口仍可用，就会尝试 LAN Direct 直连。

---

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| `RelayTunnel.swift` 中继升级检查初始实现 | 直连升级检查被瞬时 `isIdle` 条件阻塞，缺少空闲窗口等待；周期检查间隔过疏，busy 时被永久跳过 |
| `LanDirect.swift` 网络快照初始实现 | 将 `local` 简单等同于路径使用 `.wifi` / `.wiredEthernet`，未考虑 VPN 隧道接口遮蔽底层局域网接口 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `707009e6` | fix(ios): 中继回退后重新在局域网上寻找计算机；探测和握手优先，再等待空闲切换窗口；10/20/30 秒快速重试 + 前台恢复触发 |
| `d6ff4843` | fix(ios): 手机运行 VPN（Surge/Clash）时也尝试通过 Wi-Fi 直连 Mac；识别隧道下的局域网接口 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **性能退化** | 高 | 大量本应走局域网直连的请求改走中继，延迟增加 |
| **带宽消耗** | 高 | 用户数据传输和中继服务器流量均上升 |
| **功能失效** | 高 | Mac 重启 / Alma 升级后无法自动恢复直连，需手动重启 App |
| **兼容性问题** | 高 | 手机运行 VPN 时 LAN Direct 功能完全不可用 |
| **用户困惑** | 中 | 用户难以判断为何一直处于中继，排查困难 |
| **数据安全暴露面** | 低 | 流量仍加密，但增加了不必要的第三方中继路径 |

## 经验教训

### 1. 周期性恢复 / 升级检查不能依赖瞬时空闲条件

在一个持续处理请求的隧道中，要求“检查时刻完全空闲”会导致恢复动作永远没有机会执行。应该先探测，再等待一个合适的切换窗口；重试间隔也需要在回退后先快后慢。

**行动项**: 审查所有带周期性检查或自动恢复的路径，确保不会因瞬时 busy 条件而永久跳过；引入“探测 + 等待切换窗口”的模式。

### 2. 网络路径识别必须考虑 VPN / 隧道接口

VPN 应用在 iOS 上会修改路径的活动接口类型，但底层 LAN 接口可能仍然存在。只检查 `usesInterfaceType(.wifi/.wiredEthernet)` 无法覆盖这类场景，需要同时检查 `availableInterfaces` 中的实际接口构成。

**行动项**: 在所有网络类型判定中，将“底层接口存在”和“当前路径覆盖接口”分开建模；增加包含 `.other` 隧道接口的测试用例。

### 3. 网络状态恢复需要与应用生命周期联动

用户回到前台时，网络环境可能刚发生变化，例如回家、VPN 状态变化、Mac 重新上线。仅依赖固定周期检查会延迟恢复。

**行动项**: 确保应用从后台恢复到前台时主动触发网络路径重估和直连探测。

## 预防措施

### 短期

- [ ] 为 `RelayTunnel.tryDirect` 增加单元测试，模拟 busy 隧道、大帧发送、epoch 变化等场景。
- [ ] 为 `NetworkSnapshot.init` 增加 VPN 隧道 mock 测试，覆盖 `.other + .wifi`、`.other + .wiredEthernet`、蜂窝 only 等场景。
- [ ] 增加日志，记录直连检查触发原因、LAN 候选结果、等待窗口超时和最终切换结果。
- [ ] 验证 `switchSendGrace = 5s` 和 `lanSwitchWait = 15s` 在真实大文件和典型请求负载下是否足够。

### 长期

- [ ] 抽象重试调度器，支持“快速重试后指数退避 + 状态窗口等待”的通用模式。
- [ ] 建立网络路径抽象层，统一处理 Wi-Fi、以太网、蜂窝、VPN、utun 等接口的组合与优先级。
- [ ] 增加 iOS 端 E2E 测试覆盖：Mac 重启、Alma 升级、VPN 开关、后台/前台切换。
- [ ] 监控直连 vs 中继流量比例，出现异常中继占比升高时告警。

## 相关文档

- `ios-native/Alma/Relay/RelayTunnel.swift` - 中继隧道状态机、LAN 候选探测、直连升级检查、前台恢复触发
- `ios-native/Alma/Relay/LanDirect.swift` - `NetworkSnapshot` 网络本地判定、LAN 候选存储与网络路径建模