# Postmortem: iOS模拟器断线重连修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-300 |
| **严重级别** | P2 - 中等（连接恢复延迟导致体验下降） |
| **影响范围** | 所有使用 iOS 远程模拟器且网络隧道发生中断或 relay/LAN 路由切换的用户 |
| **发生时间** | 2026-11-01 15:00 ~ 2026-11-01 15:01 |
| **持续时间** | 约 1 分钟（两次修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

当 iOS 远程模拟器与宿主之间的隧道（tunnel）短暂中断，或者隧道在 relay（中继）与 LAN（局域网直连）之间发生路由切换时，`SimulatorLiveModel` 的 socket 连接会断开并进入指数退避重连流程。

原有实现中，退避等待是不可中断的：即使隧道已经恢复或路由切换已经完成，socket 仍然必须等待完整的指数退避周期（最长可达 8 秒）才会重新拨号。这导致用户在远程模拟器操作过程中遇到明显的画面停滞、输入延迟或连接恢复缓慢，影响使用体验。

该问题涉及两个层面的缺陷：

1. **退避等待无法被外部事件唤醒**：隧道恢复后，连接仍处于盲目等待中。
2. **隧道路由变化无通知机制**：`AppModel` 虽然感知路由变化，但无法通知活跃的模拟器连接立即重拨。

第一次修复提交 `3310f3f2` 引入了可取消的退避任务和 `redialers` 通知注册表，但该提交同时引入了一个 Swift 编译错误；第二次提交 `d0fd6426` 修复了该编译错误。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-01 15:00:24 | 提交主要修复：远程模拟器在隧道恢复或路由切换时立即重拨 | `3310f3f2` |
| 2026-11-01 15:01:38 | 修复退避任务编译错误 | `d0fd6426` |

## 根因分析

### 问题 1: 退避等待不可中断，导致隧道恢复后无法立即重连

**文件**: `ios-native/Alma/Agents/SimulatorModel.swift`

**问题**：原有重连循环在连接断开后，使用 `try? await Task.sleep(for:)` 进行指数退避等待。该等待没有保存任务句柄，因此无法被外部事件取消或唤醒。即使隧道已经恢复，连接仍必须等待完整的退避周期结束才能继续执行，造成不必要的延迟。

```swift
// 问题代码
attempt += 1
try? await Task.sleep(for: .seconds(min(8.0, pow(1.6, Double(attempt - 1)))))
```

**修复**：引入 `backoff` 任务引用，使退避等待可以通过 `backoff?.cancel()` 被取消。同时记录 `redialedAt` 时间，用于判断隧道是否在最近 3 秒内发生过移动；如果是，则直接跳过退避，立即重拨。

```swift
// 修复代码
// A socket closed by the tunnel moving redials straight away.
if Date.now.timeIntervalSince(redialedAt) < 3 {
    redialedAt = .distantPast
    attempt = 0
    continue
}
attempt += 1
let delay = min(8.0, pow(1.6, Double(attempt - 1)))
let wait = Task { _ = try? await Task.sleep(for: .seconds(delay)) }
backoff = wait
await wait.value
backoff = nil
```

同时新增 `tunnelMoved()` 方法，在隧道移动时取消当前退避等待：

```swift
/// The tunnel came back or moved between the relay and the LAN: a socket
/// waiting out its backoff dials now.
private func tunnelMoved() {
    redialedAt = .now
    backoff?.cancel()
}
```

### 问题 2: Tunnel 路由变化无通知机制，活跃连接无法感知隧道恢复

**文件**: `ios-native/Alma/App/AppModel.swift`

**问题**：`AppModel` 在隧道路由变化时，只更新了 `lastRoute` 和 `movedToLocal` 等内部状态，没有通知任何活跃的模拟器连接。导致 `SimulatorLiveModel` 只能被动地依赖自己的退避计时器，而无法在隧道恢复的第一时间主动重连。

```swift
// 问题代码
if route == .direct, lastRoute == .relay { movedToLocal = .now }
lastRoute = route
```

**修复**：增加 `redialers` 注册表，允许活跃连接通过 `onRedial` 注册回调。当路由变化时，遍历并触发所有注册的回调，由各连接自行取消退避并立即执行重拨。

```swift
// 修复代码
if route == .direct, lastRoute == .relay { movedToLocal = .now }
lastRoute = route
for fn in redialers.values { fn() }
```

注册表与回调管理实现如下：

```swift
/// Live sockets that redial the moment the tunnel comes back or moves
/// between the relay and the LAN, rather than after their backoff.
@ObservationIgnored private var redialers: [UUID: @MainActor () -> Void] = [:]

func onRedial(_ fn: @escaping @MainActor () -> Void) -> UUID {
    let id = UUID()
    redialers[id] = fn
    return id
}

func removeRedial(_ id: UUID) { redialers[id] = nil }
```

### 问题 3: 退避任务闭包存在 Swift 编译错误

**文件**: `ios-native/Alma/Agents/SimulatorModel.swift`

**问题**：第一个提交中，退避任务闭包写为 `let wait = Task { try? await Task.sleep(for: .seconds(delay)) }`。在 Swift 中，`try? await Task.sleep(...)` 产生 `Void?`，而该闭包既未显式忽略结果，也导致 `Task` 类型推断出现歧义，最终无法通过编译。

```swift
// 问题代码
let wait = Task { try? await Task.sleep(for: .seconds(delay)) }
```

**修复**：显式忽略可选返回值，使闭包类型明确为 `Task<Void, Never>`，恢复编译。

```swift
// 修复代码
let wait = Task { _ = try? await Task.sleep(for: .seconds(delay)) }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3310f3f2` | fix(ios): the remote simulator redials as soon as the tunnel comes back or switches route |
| `d0fd6426` | fix(ios): simulator backoff task compiles |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **连接恢复延迟** | 高 | 隧道恢复或路由切换后，模拟器最长延迟 8 秒才重连，导致操作中断 |
| **交互卡顿/断流感** | 中 | 中继与局域网切换时，模拟器画面或输入出现明显停滞 |
| **构建失败** | 低 | 首次提交引入 `Task` 闭包编译错误，可能导致本地构建或 CI 失败 |
| **资源占用** | 低 | 不可取消的退避任务可能在连接停止后仍短暂占用任务执行资源 |

## 经验教训

### 1. 网络重连的退避机制必须是可中断的

在涉及网络重连的场景中，单纯的 `sleep` 退避无法应对外部状态变化。必须保存任务句柄，并通过取消机制让等待可以被提前终止。同时，应结合事件通知，在隧道恢复时主动唤醒等待中的连接。

**行动项**: 审查所有网络重连逻辑，确保退避等待可取消；制定统一的重连调度组件。

### 2. 全局状态变化应通过注册表通知订阅者

`AppModel` 维护 `redialers` 注册表是一种轻量级的观察者模式实现。它使活跃连接可以感知隧道路由变化，而不必依赖轮询或固定计时器。每个注册回调都应返回唯一 ID，并在连接停止时正确注销，避免内存泄漏。

**行动项**: 对 `TunnelRoute` 变化建立正式的事件系统，并添加生命周期管理（注册/注销）测试。

### 3. 提交前必须确保编译通过

本次事故中，主要修复提交引入了编译错误，虽然第二分钟即修复，但也表明提交前缺乏本地编译或快速 CI 检查。Swift 中 `Task` 闭包搭配 `try? await` 容易引发类型推断或未使用结果问题，必须通过编译验证。

**行动项**: 在 pre-commit hook 中增加 `xcodebuild` 或 `swift build` 快速编译检查；将编译错误视为阻断合并的条件。

## 预防措施

### 短期

- [ ] 为 `tunnelMoved()` 与 `backoff?.cancel()` 添加单元测试，模拟隧道恢复并断言重拨立即发生。
- [ ] 在 CI 中增加 iOS native target 的编译步骤，防止类似 `Task` 闭包编译错误。
- [ ] 回归测试路由切换场景，验证 relay/LAN 切换时连接恢复时间低于预期阈值。

### 长期

- [ ] 抽象统一的重连调度器，支持事件驱动唤醒与可取消退避。
- [ ] 将 `AppModel` 的 `redialers` 通知机制扩展为正式的事件总线，支持多订阅者与生命周期自动清理。
- [ ] 增加 E2E 测试覆盖远程模拟器在隧道中断、路由切换、并发连接等场景。

## 相关文档

- `ios-native/Alma/Agents/SimulatorModel.swift` - 远程模拟器连接、重连循环与退避任务管理
- `ios-native/Alma/App/AppModel.swift` - Tunnel 路由变化处理与 `redialers` 通知注册表