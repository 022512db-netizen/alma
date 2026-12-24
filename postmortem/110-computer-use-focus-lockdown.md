# Postmortem: 电脑控制点击与前台焦点争抢问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-110 |
| **严重级别** | P1 - 高优先级（核心交互异常，严重影响电脑控制可用性与用户当前工作流） |
| **影响范围** | 所有使用 `computer-use` 对后台应用进行点击、滚动、拖拽、键盘输入、冷启动后交互的用户；尤其影响 Electron / CEF / Cocoa 类应用（如网易云音乐、Slack、Discord、VS Code 等） |
| **发生时间** | 2026-04-20 14:12 ~ 2026-04-21 19:17 |
| **持续时间** | 约 29 小时 5 分钟 |
| **修复 Commits** | 7 个 |

## 事故描述

本次事故发生在 `computer-use` 的后台应用交互链路中，表现为**点击发出但目标应用无响应**、**目标应用短暂或持续抢占前台焦点**、**真实鼠标光标被系统事件路径挪动**、以及**虚拟光标（lens overlay）显示在用户当前前台应用上方造成视觉干扰**。这些问题在对后台窗口进行自动化点击时尤为明显，在 Electron / CEF 应用中更严重，因为这些应用不仅要求事件送达目标进程，还会检查窗口是否为 key / app 是否 active；单纯 `CGEventPostToPid` 并不足以保证事件被真正处理。

事故的本质不是单一 bug，而是一个**前台焦点、键窗口状态、事件投递路径、视觉反馈层级**相互耦合的系统性问题。为了消除“点击无效”，最初修复尝试通过激活目标应用来确保点击生效，但这又引入了前台闪烁和焦点争抢；随后为消除闪烁又回避显式激活，但这使某些应用重新丢弃事件；同时，缺失 `pid` 时的全局 HID fallback 会移动用户真实光标，造成“Alma 偷走鼠标”的严重体验问题。最终需要通过**私有 CPS key-focus 机制、前台锁定、防抢占观察器、AX 优先点击策略、overlay 遮挡判断、彻底禁用 HID 全局投递 fallback**等一系列修复，才完成可用性与无打扰性的平衡。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-20 14:12 | 修复后台点击“发出了但无效”，通过临时激活目标 app 保证点击注册 | `b0239320` |
| 2026-04-21 15:18 | 修复被遮挡目标点击场景的 lens 错位显示，并重新引入隐式激活保证后台点击可达 | `48fed5d7` |
| 2026-04-21 15:41 | 主要修复：改用 CPS key-focus，使目标窗口变为 key 但不抢系统前台 | `82f69304` |
| 2026-04-21 16:06 | 修复真实鼠标被劫持：移除 `event.post(tap: .cghidEventTap)` fallback | `aa5210ee` |
| 2026-04-21 16:35 | 修复目标应用在点击处理过程中自激活抢占前台；AX 优先 + 前台保护 watcher | `12a5d351` |
| 2026-04-21 17:51 | 修复冷启动与点击阶段的焦点闪烁：改为“只允许原前台”锁定模式 | `09a8a220` |
| 2026-04-21 19:17 | 扩大锁定时间窗并加入 Electron 补偿 watcher，解决延迟数秒的自激活 | `b7cf58b0` |

## 根因分析

### 核心问题：将“事件送达”误认为“事件会被目标应用处理”

在 macOS 上，`CGEventPostToPid` 只能保证事件进入目标进程队列，但**不能保证应用最终消费该事件**。对于 Electron / CEF / 部分 Cocoa 应用，事件是否被处理依赖于：

1. 目标窗口是否为 **key window**
2. 目标应用/窗口是否处于 **active / front / key-focus** 允许状态
3. 目标应用是否会在点击处理后**主动调用** `activateIgnoringOtherApps`
4. 事件投递是否走了**全局 HID 路径**从而副作用性地移动真实鼠标
5. 视觉层（overlay）是否错误地在用户前台 app 上方渲染

因此，问题并非“单个点击 API 写错”，而是对 macOS 事件、焦点、Window Server、AppKit、AX 和 overlay 层级之间关系的系统性低估。

---

### 问题 1: 后台点击仅投递到 pid，不足以让目标应用真正处理事件

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：最初实现中，点击、滚动、拖拽、按键、输入等操作仅在 `withFocusPreserved` 中执行，但没有在调用层面将目标 `pid` 明确传入焦点保护逻辑，导致后台应用虽然收到了 `CGEvent`，却可能因为窗口不是 key / app 不是 active 而直接丢弃事件。该问题在网易云音乐、Electron、CEF 类应用中表现为“点击成功但没有任何效果”。

```typescript
// 问题代码
try withFocusPreserved {
```

该模式在以下函数中均存在：
- `click`
- `scroll`
- `drag`
- `pressKey`
- `typeText`

**修复**：所有事件派发入口显式把目标 `pid` 传给 `withFocusPreserved(activating: pid)`，在事件派发前为目标应用建立可处理事件的上下文。

```typescript
// 修复代码
try withFocusPreserved(activating: pid) {
```

**深入原因**：

- 原实现假设“后台窗口 + `postToPid` = 可点击”，这一假设对 Finder、Notes 等部分原生 App 成立，但对 Electron / CEF 不成立。
- 这些应用内部会在自己的 renderer / event loop 中进一步检查窗口是否 key、应用是否 active；不满足条件时会静默丢弃输入。
- 这是一次典型的**平台行为差异被抽象层掩盖**的问题：接口语义看起来统一，实际系统行为不统一。

---

### 问题 2: 通过 `NSRunningApplication.activate()` 保证点击生效，但会带来可见闪烁和前台切换

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：为了解决后台点击无效，早期修复在 `withFocusPreserved` 中对目标应用执行显式激活，并等待系统把窗口标记为 key 后再发事件。这确实提高了点击成功率，但副作用是前台 app 短暂切换、菜单栏/ Dock 高亮变化、用户可感知闪烁。

```typescript
// 问题代码
private static func withFocusPreserved<T>(_ body: () throws -> T) throws -> T {
    let originalFront = NSWorkspace.shared.frontmostApplication

    let result = try body()
    RunLoop.main.run(until: Date().addingTimeInterval(0.01))
    if let orig = originalFront,
       let current = NSWorkspace.shared.frontmostApplication,
       current.processIdentifier != orig.processIdentifier
    {
        orig.activate(options: [])
    }
    return result
}
```

后续引入显式激活的版本：

```typescript
// 问题代码
if let pid = targetPid, pid > 0,
   originalFront?.processIdentifier != pid,
   let target = NSRunningApplication(processIdentifier: pid),
   !target.isTerminated
{
    target.activate(options: [])
    usleep(150_000)
    activated = true
}
```

**修复**：后续改用 CPS 私有 API，仅将目标窗口提升为 key，而不把整个进程切到系统前台，从根本上规避显式激活的闪烁副作用。

```typescript
// 修复代码
if let pid = targetPid, pid > 0 {
    _ = makeWindowKeyWithoutActivating(pid: pid)
}
```

**深入原因**：

- `activate()` 语义过强：它改变的是整个 app 的系统前台状态，而不只是“让目标窗口可接收点击”。
- 这里真正需要的是“key focus”，而不是“frontmost process”。
- 将“可点击”与“前台 app 切换”绑定，是架构层面的过度操作。

---

### 问题 3: 使用 `activate()` 的零闪烁方案不稳定，真正正确的语义是 CPS 层 key-focus，而非 AppKit 层前台激活

**文件**: `computer-use/src/FocusStealth.swift`, `computer-use/src/EventDispatch.swift`, `computer-use/build.sh`

**问题**：即使把 `activate()` 包裹在 FocusStealPreventer tap 内，仍然属于 AppKit 层激活，不能从语义上保证“窗口 key 但 app 不前台”。系统可见状态仍可能被波及，且实现路径与 Codex 实际采用机制不一致。

旧思路依赖 `NSRunningApplication.activate()`：

```typescript
// 问题代码
target.activate(options: [.activateIgnoringOtherApps])
activatedTarget = target
usleep(60_000)
```

**修复**：引入私有 Carbon CPS API，使用 `SetFrontProcessWithOptions(..., kSetFrontProcessFrontWindowOnly)` 将目标进程的前窗设为 key window，而不是把目标应用设为系统 front process。

```typescript
// 修复代码
private let kSetFrontProcessFrontWindowOnly: UInt32 = 1 << 0

@_silgen_name("GetProcessForPID")
private func _GetProcessForPID(_ pid: pid_t, _ psn: UnsafeMutablePointer<PSN>) -> OSStatus

@_silgen_name("SetFrontProcessWithOptions")
private func _SetFrontProcessWithOptions(_ psn: UnsafePointer<PSN>, _ options: UInt32) -> OSStatus

@discardableResult
func makeWindowKeyWithoutActivating(pid: pid_t) -> Bool {
    var psn = PSN(highLongOfPSN: 0, lowLongOfPSN: 0)
    guard _GetProcessForPID(pid, &psn) == 0 else { return false }
    let err = _SetFrontProcessWithOptions(&psn, kSetFrontProcessFrontWindowOnly)
    return err == 0
}
```

并在构建脚本中显式链接 Carbon：

```typescript
// 修复代码
FRAMEWORKS=(-framework AppKit -framework ApplicationServices -framework Carbon -framework CoreGraphics -framework CoreServices -framework ImageIO -framework ScreenCaptureKit -framework Vision)
```

**深入原因**：

- 之前混淆了三个不同概念：
  - frontmost process
  - active app
  - key window / key focus
- 真正满足后台点击成功且不打扰用户的条件是：**目标窗口获得 key-focus，但用户前台 app 不变**。
- 这不是普通公开 API 的常规用法，因此需要下探到 CPS 语义层。

---

### 问题 4: 缺失 pid 时回退到 HID 全局投递路径，导致真实鼠标光标被移动

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：原始 `post` 实现中，如果调用方未提供 `pid`，代码会回退到 `event.post(tap: .cghidEventTap)`。这条路径会通过 Window Server 路由事件，并把系统真实鼠标移动到事件指定位置，导致用户看到自己的光标被“抢走”。

```typescript
// 问题代码
private static func post(_ event: CGEvent, toPid pid: pid_t?) {
    event.setIntegerValueField(.eventSourceUserData, value: AlmaSyntheticEventSentinel)
    if let p = pid, p > 0 {
        event.postToPid(p)
    } else {
        event.post(tap: .cghidEventTap)
    }
}
```

**修复**：彻底移除 `event.post()` fallback。若调用方没有显式 pid，则回退到当前前台应用 pid 继续 `postToPid`；若 pid 仍无法解析，则直接丢弃事件，宁可不点击，也绝不移动用户光标。

```typescript
// 修复代码
private static func post(_ event: CGEvent, toPid pid: pid_t?) {
    event.setIntegerValueField(.eventSourceUserData, value: AlmaSyntheticEventSentinel)
    let effective: pid_t = {
        if let p = pid, p > 0 { return p }
        return NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
    }()
    if effective > 0 {
        event.postToPid(effective)
    }
}
```

**深入原因**：

- 原实现把“缺 pid”当成普通兼容场景处理，但实际上不同投递路径的副作用完全不同。
- 从用户体验角度，**未送达事件 < 偷走真实光标**；权衡优先级被写反了。
- 这是一个典型的 fallback 设计错误：为了“尽量成功”而引入了更严重副作用。

---

### 问题 5: 目标应用会在自己的点击处理逻辑中自激活，导致前台被抢占

**文件**: `computer-use/src/AXBridge.swift`, `computer-use/src/FocusStealth.swift`, `computer-use/src/EventDispatch.swift`

**问题**：即使 Alma 自己不调用 `activate()`，目标应用也可能在收到点击后，从其 click handler 内部执行 `[NSApp activateIgnoringOtherApps:]`。这意味着即便事件派发路径正确，目标 app 仍可能在点击后瞬间成为前台。

原始点击策略优先使用物理点击（CGEvent）：

```typescript
// 问题代码
enum ClickStrategy: String { case auto, physical, ax }

let prefersPhysical: Bool = {
    switch strategy {
    case .physical: return true
    case .ax: return false
    case .auto: return center != nil
    }
}()

if prefersPhysical, let c = center {
    try EventDispatch.click(at: c, button: button, clickCount: clickCount, pid: entry.pid)
    if shouldRenderLens { LensOverlay.shared.clickPulse() }
    return
}
```

**修复 1：AX 优先策略**

在 `.auto` 模式下优先尝试 `AXPress / AXPick / AXConfirm`，只有元素没有 AX action 时才回退到物理点击。AX 路径通过辅助功能服务器执行，不进入目标 app 的普通鼠标事件处理链，因此不会触发很多 app 的自激活逻辑。

```typescript
// 修复代码
let wantAX = (strategy != .physical) && button == .left && clickCount <= 1
if wantAX {
    let actions = copyActionNames(entry.element)
    for a in [kAXPressAction, kAXPickAction, kAXConfirmAction] where actions.contains(a as String) {
        let err = AXUIElementPerformAction(entry.element, a as CFString)
        try throwIfAXError(err, context: "performing \(a)", ref: ref)
        if shouldRenderLens { LensOverlay.shared.clickPulse() }
        return
    }
    if strategy == .ax {
        throw CUError.actionUnsupported("click with strategy=ax: no AXPress/AXPick/AXConfirm on element")
    }
}
```

**修复 2：加入前台保持观察器**

新增 `PreserveFrontmostWatcher`，监听 `NSWorkspace.didActivateApplicationNotification`，一旦发现任何非原前台进程被激活，立即在同一主循环周期内恢复原前台。

```typescript
// 修复代码
final class PreserveFrontmostWatcher {
    private let preservePid: pid_t
    private var observer: NSObjectProtocol?

    init(preservePid: pid_t) {
        self.preservePid = preservePid
    }

    func begin() {
        let center = NSWorkspace.shared.notificationCenter
        observer = center.addObserver(
            forName: NSWorkspace.didActivateApplicationNotification,
            object: nil,
            queue: .main
        ) { [weak self] notif in
            guard let self = self else { return }
            guard let app = notif.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication else { return }
            if app.processIdentifier != self.preservePid {
                _ = restoreFrontProcess(pid: self.preservePid)
            }
        }
    }

    func end() {
        if let o = observer {
            NSWorkspace.shared.notificationCenter.removeObserver(o)
        }
        observer = nil
    }
}
```

**深入原因**：

- 之前仅控制 Alma 自身行为，却没有控制“目标应用的点击后行为”。
- 在 Cocoa / Electron 中，点击处理链可能隐式触发 app 自激活，这属于**目标侧副作用**。
- 因此修复必须同时覆盖：
  1. 尽量绕开目标 click handler（AX 优先）
  2. 一旦目标仍自激活，立即抢回原前台（watcher）

---

### 问题 6: 焦点保护是“黑名单思维”，但冷启动和点击期间存在先发竞争，导致首个激活事件漏拦截

**文件**: `computer-use/src/Daemon.swift`, `computer-use/src/EventDispatch.swift`, `computer-use/src/FocusStealth.swift`

**问题**：早期方案倾向于“发现目标 pid 后加入 disallow 列表”，这在冷启动场景下不可靠，因为 `NSWorkspace.openApplication` 的 completion 回调出现在目标 app 的 `applicationDidFinishLaunching` 之后，已经晚于第一次自激活。也就是说，**先有抢前台事件，后才有 pid 黑名单**，天然存在 race condition。

冷启动解析逻辑原来直接启动 app 并等待：

```typescript
// 问题代码
if let app = try? runAsync({ try await AXBridge.launchApp(bundle: bundle, activates: false) }) {
    Thread.sleep(forTimeInterval: 0.4)
    return app.processIdentifier
}
```

**修复**：改为“默认锁定原前台 onlyAllowPid”而不是“事后禁止目标 pid”。在点击和冷启动窗口期间，只允许原前台应用的激活事件通过，其他一律在 CPS tap 层面吞掉。

```typescript
// 修复代码
let originalFrontPid: pid_t = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0

let preventer = FocusStealPreventer()
preventer.begin()
if originalFrontPid > 0 {
    FocusStealPreventer.setOnlyAllow(originalFrontPid)
}

let app = try? runAsync({ try await AXBridge.launchApp(bundle: bundle, activates: false) })
```

点击期间同样切换为锁定原前台模式：

```typescript
// 修复代码
let originalFrontPid: pid_t = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
let lockFrontmost = originalFrontPid > 0 && originalFrontPid != targetPid

FocusStealPreventer.addDisallowed(targetPid)

if lockFrontmost {
    FocusStealPreventer.setOnlyAllow(originalFrontPid)
}
```

**深入原因**：

- “禁止目标 pid”是**事后识别**模型，无法覆盖“目标尚未完全启动、尚未获得 pid 黑名单资格”之前的首个抢占。
- “只允许原前台”是**事前白名单**模型，天然更适合竞争性窗口。
- 这属于状态机设计错误：对一个需要强一致保护的窗口，使用了弱约束的黑名单策略。

---

### 问题 7: Electron 的延迟自激活超出短时间保护窗口，导致数秒后仍会抢前台

**文件**: `computer-use/src/Daemon.swift`, `computer-use/src/EventDispatch.swift`

**问题**：初始保护窗口过短。点击后的 0.6s、启动后的 2.5s 对原生 app 可能足够，但对 Electron 不足。Electron 常见链路是 renderer → main IPC → `activateIgnoringOtherApps`，可能在点击落地 1~3 秒后才触发，超出保护窗口后依然会短暂成为前台。

原保护时长：

```typescript
// 问题代码
DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) {
    if lockFrontmost {
        FocusStealPreventer.setOnlyAllow(nil)
    }
    FocusStealPreventer.removeDisallowed(pidToRelease)
    preventer.end()
}
```

以及启动侧较短窗口：

```typescript
// 问题代码
DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
    FocusStealPreventer.setOnlyAllow(nil)
}
DispatchQueue.main.asyncAfter(deadline: .now() + 2.5) {
    if let p = newPid {
        FocusStealPreventer.removeDisallowed(p)
    }
    preventer.end()
}
```

**修复**：将点击保护扩展到 5 秒，启动保护扩展到 8 秒，并在启动链路中也加入 `PreserveFrontmostWatcher` 作为补偿。

```typescript
// 修复代码
DispatchQueue.main.asyncAfter(deadline: .now() + 5.0) {
    if lockFrontmost {
        FocusStealPreventer.setOnlyAllow(nil)
    }
    FocusStealPreventer.removeDisallowed(pidToRelease)
    preventer.end()
    w?.end()
}
```

```typescript
// 修复代码
if originalFrontPid > 0 {
    FocusStealPreventer.setOnlyAllow(originalFrontPid)
    watcher = PreserveFrontmostWatcher(preservePid: originalFrontPid)
    watcher?.begin()
}

DispatchQueue.main.asyncAfter(deadline: .now() + 8.0) {
    FocusStealPreventer.setOnlyAllow(nil)
    if let p = newPid {
        FocusStealPreventer.removeDisallowed(p)
    }
    preventer.end()
    w?.end()
}
```

**深入原因**：

- 之前对“目标应用的后续异步行为”估计过于乐观，默认认为点击后的副作用会在几百毫秒内完成。
- Electron 实际上有更长、更分层的异步链路，尤其是冷启动后首轮交互。
- 保护窗口长度需要基于**目标生态的最坏路径**而非理想路径设计。

---

### 问题 8: 虚拟光标 overlay 未考虑目标窗口被遮挡，导致用户看到光标漂浮在自己的前台应用上

**文件**: `computer-use/src/Overlay.swift`, `computer-use/src/WindowList.swift`

**问题**：虚拟光标 overlay 处于 `.floating / .overlay` 层级，天然在其他 app 窗口上方。如果目标窗口在后台且被用户当前前台窗口遮挡，overlay 仍会在屏幕对应位置显示，用户会误以为 Alma 在自己当前使用的 app 上“悬浮操作”。

原实现中 `showAt` 只判断是否启用，不判断目标窗口在该点是否可见：

```typescript
// 问题代码
func showAt(axPoint point: CGPoint, slideMs: Int = 180) {
    guard isEnabled else { return }
    let (target, screen) = axPointToCocoa(point)
    let dur = runMainBlocking { [unowned self] in
        self.activate(on: screen)
```

**修复**：新增 `WindowList.isWindowVisibleAtPoint(windowId:point:)`，从前到后遍历 `CGWindowListCopyWindowInfo`，判断点击点上方最顶层普通窗口是否就是目标窗口。若目标在该点被其他窗口遮挡，则不渲染 lens，并淡出已有显示状态。

```typescript
// 修复代码
if let wid = targetWindowID,
   !WindowList.isWindowVisibleAtPoint(windowId: wid, point: point)
{
    DispatchQueue.main.async { self.fadeOutAndOrderOut() }
    return
}
```

窗口可见性判断实现：

```typescript
// 修复代码
static func isWindowVisibleAtPoint(windowId: CGWindowID, point: CGPoint) -> Bool {
    let opts: CGWindowListOption = [.excludeDesktopElements, .optionOnScreenOnly]
    guard let arr = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] else {
        return true
    }
    for info in arr {
        let layer = (info[kCGWindowLayer as String] as? Int) ?? 0
        guard layer == 0 else { continue }
        guard let wid = info[kCGWindowNumber as String] as? CGWindowID else { continue }
        guard let boundsDict = info[kCGWindowBounds as String] as? [String: Any] else { continue }
        let rect = CGRect(
            x: (boundsDict["X"] as? CGFloat) ?? 0,
            y: (boundsDict["Y"] as? CGFloat) ?? 0,
            width: (boundsDict["Width"] as? CGFloat) ?? 0,
            height: (boundsDict["Height"] as? CGFloat) ?? 0
        )
        if rect.contains(point) {
            return wid == windowId
        }
    }
    return false
}
```

**深入原因**：

- overlay 的视觉层级和目标窗口的真实可见性并不是一回事。
- 之前系统将“点击目标坐标”直接映射为“可以显示虚拟光标的位置”，忽略了 z-order / 遮挡关系。
- 这是 UI 反馈层与实际交互对象未对齐的问题。

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b0239320` | fix(computer-use): briefly activate target app so background clicks actually register |
| `48fed5d7` | fix(computer-use): clicks on occluded targets land + lens stays hidden |
| `82f69304` | fix(computer-use): CPS key-focus activation — clicks land, Chrome stays frontmost |
| `aa5210ee` | fix(computer-use): eliminate cursor-stealing fallback path |
| `12a5d351` | fix(computer-use): prevent target self-activation stealing frontmost |
| `09a8a220` | fix(computer-use): zero-flicker lockdown during launch and click |
| `b7cf58b0` | fix(computer-use): extend frontmost lockdown + reactive watcher for Electron |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **后台点击失效** | 高 | 对后台应用发出的点击、滚动、拖拽、按键可能“看似执行但无效果” |
| **前台焦点被抢占** | 高 | 目标应用可能在冷启动或点击后抢到前台，打断用户当前工作流 |
| **视觉闪烁** | 中 | 菜单栏、Dock 高亮、窗口焦点状态可能发生可见抖动或闪烁 |
| **真实鼠标被移动** | 严重 | 缺失 pid 时走 HID 全局投递路径，导致用户真实光标被系统挪动 |
| **虚拟光标误显示** | 中 | 目标窗口被遮挡时，虚拟光标仍显示在用户前台应用上方，造成强烈困惑 |
| **冷启动后交互不稳定** | 高 | 自动启动后台应用后，首轮点击可能失效或触发目标 app 自激活 |
| **Electron/CEF 兼容性差** | 高 | Electron、CEF、部分 Cocoa app 更容易丢事件、延迟抢焦点或出现晚到的自激活 |

## 经验教训

### 1. “事件送达”不等于“事件被处理”

在桌面自动化中，向目标进程投递事件只是第一步。目标应用是否真正消费事件，取决于 key window、active state、内部事件循环以及框架实现（Cocoa / Electron / CEF）。

**行动项**: 为所有输入注入链路建立“投递成功 / 应用处理成功 / UI 状态变化成功”三级验证标准，不再以 `postToPid` 成功作为唯一完成条件。

### 2. 不要把“让后台窗口可点击”和“激活目标应用”为同一个动作

`NSRunningApplication.activate()` 语义过强，会改变系统前台 app；而需求只是让后台窗口具备接收事件的 key-focus。以后在焦点相关问题上，必须先明确系统层级语义：frontmost、active、key window、AX action 分别解决什么问题。

**行动项**: 建立 macOS 焦点模型设计文档，约束后续实现不得使用 `activate()` 替代 key-focus 语义，除非明确接受用户可见前台切换。

### 3. fallback 不能以“尽量成功”为唯一目标，必须考虑副作用上界

`event.post(tap: .cghidEventTap)` 作为“缺 pid 时兜底”虽然提高了事件送达概率，但其代价是移动用户真实鼠标，副作用远大于事件丢失本身。

**行动项**: 审查所有自动化 fallback 分支，建立“副作用优先级”原则：宁可失败，也不能破坏用户当前输入设备与前台上下文。

### 4. 对 Electron / CEF 的保护时间窗必须按最坏异步链路设计

Electron 的 renderer → main IPC、自激活调用、延迟 UI 初始化都可能远超原生 app 的时间尺度。几百毫秒级别的窗口不足以覆盖真实场景。

**行动项**: 为 Electron / CEF 单独建立兼容测试矩阵，覆盖冷启动、首次点击、延迟自激活、窗口被遮挡、前台锁定等路径。

## 预防措施

### 短期
- [ ] 为 `computer-use` 增加集成测试：后台点击、冷启动后点击、目标自激活、前台不变、真实鼠标不移动
- [ ] 为所有 `EventDispatch` 调用链增加 pid 解析与缺失日志，杜绝再次落入全局 HID fallback
- [ ] 增加针对 Electron / CEF 应用的回归测试用例（网易云音乐、Slack、Discord、VS Code）
- [ ] 为 overlay 增加更多 z-order / 遮挡场景测试，验证不会在用户当前工作区错误渲染

### 长期
- [ ] 抽象统一的“焦点控制层”，将 CPS key-focus、frontmost 锁定、watcher、AX 优先策略收敛到单一模块
- [ ] 为桌面自动化动作建立平台语义模型：输入投递、焦点状态、窗口可见性、视觉反馈分层治理
- [ ] 建立端到端录屏与前台状态采样工具，自动验证“点击成功但用户无感知打扰”
- [ ] 对私有 API 依赖（CPS）建立兼容性检查与降级策略，降低系统版本变化带来的回归风险

## 相关文档

- `computer-use/src/EventDispatch.swift` - 事件派发、焦点保护、pid 投递与鼠标/键盘输入主逻辑
- `computer-use/src/FocusStealth.swift` - CPS key-focus、焦点窃取抑制、前台保持 watcher
- `computer-use/src/AXBridge.swift` - AX 点击策略与 AX/物理点击路径切换
- `computer-use/src/Overlay.swift` - 虚拟光标（lens overlay）显示逻辑
- `computer-use/src/WindowList.swift` - 屏幕窗口列表与点击点可见性判断
- `computer-use/src/Daemon.swift` - 冷启动自动拉起应用、pid 解析、前台保持封装
- `computer-use/build.sh` - Carbon framework 链接与构建配置