# Postmortem: 电脑控制目标应用定位与启动链路问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-111 |
| **严重级别** | P1 - 高优先级（核心功能错误，可能影响用户控制体验与安全边界） |
| **影响范围** | 所有使用 `computer-use` 对指定应用执行点击、右键、拖拽、输入文本、按键、基于视觉引用 `v*` 操作的用户，尤其是在仅提供 `bundle`、目标应用未运行、或 UI 元素在快照与操作之间发生重建的场景 |
| **发生时间** | 2026-04-21 16:13 ~ 2026-04-22 21:36 |
| **持续时间** | 约 29 小时 23 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故集中暴露了 `computer-use` 在“目标应用定位、事件投递、应用启动、元素引用稳定性”这一整条链路上的多个设计缺陷。

最核心的问题是：系统原先允许在没有明确目标 `pid` 的情况下发起输入事件，而这类缺失目标上下文的事件存在退化到全局 HID 投递路径的风险。该路径会通过 Window Server 处理事件，并可能移动用户真实鼠标光标，破坏“后台静默控制目标应用、且不干扰用户当前前台操作”的核心产品承诺。为防止这一安全与体验问题，系统首先改为在类型层面强制所有事件调用必须携带 `pid`。但这一修复随即暴露了第二层问题：模型或调用方经常只知道目标应用的 `bundle`，并不会显式传递 `pid`，导致点击、输入、拖拽等操作大量失败。随后系统补充了“`bundle` 自动解析为运行中应用 `pid`”的逻辑，但又发现当目标应用尚未启动时，即使提供了正确的 `bundle`，操作仍然失败。最终，系统进一步支持在 `bundle` 已给定但应用未运行时，后台自动启动目标应用并继续完成操作。

除目标应用定位问题外，另一类高频失败来自 AX 元素引用过期。用户或模型先执行快照，再基于返回的元素引用执行动作；但真实 UI 经常在极短时间内发生重绘、列表重排、弹窗重建，导致原始 `AXUIElement` 失效并返回 `ref_stale`。这使得代理必须频繁重新快照才能继续操作，显著降低成功率和交互流畅性。最后一个修复引入了“基于元素描述符的重新查找与静默重绑”，在元素被销毁但逻辑上仍存在唯一等价元素时，可以自动恢复引用，减少不必要的重新快照。

整体来看，这不是单点 bug，而是一次围绕“目标对象必须明确、动作链路必须可恢复、失败语义必须与模型能力匹配”的系统性修复。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-21 16:13 | 修复事件分发入口：`pid` 在编译期强制必填，彻底删除可能落到全局 HID 路径的分支 | `afad6037` |
| 2026-04-21 17:14 | 修复动作调用兼容性：支持仅传 `bundle` 自动解析运行中应用的 `pid` | `537b3384` |
| 2026-04-21 17:21 | 修复冷启动链路：目标应用未运行时，基于 `bundle` 后台自动启动并返回 `pid` | `ef424357` |
| 2026-04-22 21:36 | 提升元素稳定性：为 AX 元素引入 descriptor-based refetch，自动重绑失效引用 | `4a7f9b70` |

## 根因分析

### 核心问题：动作执行链路对“目标应用身份”建模不完整

系统最初在事件分发层将 `pid` 设计为可选参数，这意味着“目标应用”并不是一个强制前提，而是一个可缺省的附加信息。这个设计在 API 易用性上看似方便，实际上破坏了底层事件投递的安全边界：一旦缺失 `pid`，系统就必须决定“投递给谁”，而任何隐式回退机制都有可能绕到全局事件通道，进而影响真实鼠标或用户当前前台应用。

进一步地，上层 Daemon 虽然知道某些动作理论上应当针对具体应用执行，但并没有将“定位目标应用”抽象为统一、可靠、可恢复的前置步骤。调用方可能提供 `pid`，也可能只提供 `bundle`，也可能目标应用还没启动；这些情况在初始设计中分散处理甚至完全未处理，导致修复一个层面后，其他层面的链路缺陷立即暴露。

最后，元素引用系统将 AX 元素视为稳定对象，但真实桌面 UI 中，元素对象生命周期非常短。缺少“失效后根据身份特征重新查找”的机制，使系统过度依赖快照瞬时一致性，这在动态 UI 中不成立。

---

### 问题 1: 事件分发层将 `pid` 设计为可选，存在回退到错误投递路径的结构性风险

**文件**: `computer-use/src/EventDispatch.swift`, `computer-use/src/AXBridge.swift`

**问题**：  
`EventDispatch` 的公共入口函数（如 `click`、`secondaryClick`、`scroll`、`drag`、`pressKey`、`typeText`）以及 `AXBridge` 中基于像素坐标的动作函数，原先都将 `pid` 设计为 `pid_t?`。这意味着调用方可以在没有明确目标进程的情况下发起动作。虽然 diff 中未完整展示旧版 `post()` 的全部实现，但 commit 信息已经明确指出：旧逻辑中存在 `nil pid` 时退回 `event.post(tap: .cghidEventTap)` 的分支，这会走全局 HID 路径并移动真实鼠标。

这是本次事故中最严重的根因，因为它触及了“不能影响用户真实鼠标与前台工作流”的底线。

```typescript
// 问题代码
static func click(
    at point: CGPoint,
    button: MouseButton = .left,
    clickCount: Int = 1,
    pid: pid_t? = nil,
    modifiers: CGEventFlags = []
) throws {

static func secondaryClick(at point: CGPoint, pid: pid_t? = nil) throws {

static func scroll(
    at point: CGPoint,
    direction: String,
    pages: Int = 1,
    pid: pid_t? = nil
) throws {

static func drag(
    from start: CGPoint,
    to end: CGPoint,
    button: MouseButton = .left,
    pid: pid_t? = nil,
    steps: Int = 12
) throws {

static func pressKey(_ combo: String, pid: pid_t? = nil) throws {

static func typeText(_ text: String, pid: pid_t? = nil) throws {

private static func withFocusPreserved<T>(activating targetPid: pid_t? = nil, _ body: () throws -> T) throws -> T {
    var assertion: AXEnablementAssertion?
    if let pid = targetPid, pid > 0 {
        assertion = AXEnablementAssertion(pid: pid)
    }

    if let pid = targetPid, pid > 0 {
        _ = makeWindowKeyWithoutActivating(pid: pid)
    }

private static func clickAtPoint(
    at point: CGPoint,
    pid: pid_t?,
    button: EventDispatch.MouseButton = .left,
    clickCount: Int = 1,
    showCursor: Bool = true
) throws {

static func drag(
    from start: CGPoint,
    to end: CGPoint,
    pid: pid_t?,
    button: EventDispatch.MouseButton = .left,
    showCursor: Bool = true
) throws {
```

**修复**：  
修复方式不是在运行时增加更多 `guard`，而是直接在类型系统层面把 `pid` 改成非可选。这一点非常关键：它把“目标应用明确”从运行时约束提升为编译期约束，彻底阻断调用方“忘记传 pid”的可能性。

同时，`withFocusPreserved` 也改成必须接收 `targetPid`，不再容忍 `nil` 分支；`AXBridge.clickAtPoint` 与 `AXBridge.drag` 一并收紧为必须传入 `pid`。这种修改保证了所有动作最终只能通过 `postToPid` 投递到特定进程。

```typescript
// 修复代码
static func click(
    at point: CGPoint,
    button: MouseButton = .left,
    clickCount: Int = 1,
    pid: pid_t,
    modifiers: CGEventFlags = []
) throws {

static func secondaryClick(at point: CGPoint, pid: pid_t) throws {

static func scroll(
    at point: CGPoint,
    direction: String,
    pages: Int = 1,
    pid: pid_t
) throws {

static func drag(
    from start: CGPoint,
    to end: CGPoint,
    button: MouseButton = .left,
    pid: pid_t,
    steps: Int = 12
) throws {

static func pressKey(_ combo: String, pid: pid_t) throws {

static func typeText(_ text: String, pid: pid_t) throws {

private static func withFocusPreserved<T>(activating targetPid: pid_t, _ body: () throws -> T) throws -> T {
    var assertion: AXEnablementAssertion? = AXEnablementAssertion(pid: targetPid)

    _ = makeWindowKeyWithoutActivating(pid: targetPid)

private static func clickAtPoint(
    at point: CGPoint,
    pid: pid_t,
    button: EventDispatch.MouseButton = .left,
    clickCount: Int = 1,
    showCursor: Bool = true
) throws {

static func drag(
    from start: CGPoint,
    to end: CGPoint,
    pid: pid_t,
    button: EventDispatch.MouseButton = .left,
    showCursor: Bool = true
) throws {
```

---

### 问题 2: Daemon 动作入口直接读取可选 `pid`，导致修复后大量合法调用被拒绝

**文件**: `computer-use/src/Daemon.swift`

**问题**：  
在第一阶段修复之后，底层事件分发已不允许 `pid` 缺失，但上层 `Daemon` 仍然把 `pid` 视为调用方必须显式提供的参数。现实中，模型和调用方非常常见的调用形式是只知道目标应用 `bundle`，例如：

- `click({ bundle: "com.netease.163music", x, y })`
- `type_text({ bundle: "...", text: "..." })`
- `press_key({ bundle: "...", key: "cmd+s" })`

这些请求在语义上已经足够指定目标应用，但系统却要求调用方额外知道运行时 `pid`，导致功能从“安全但可用”退化为“安全但难以使用”。这类失败会表现为大量 `requires pid` 或类似错误。

```typescript
// 问题代码
let actionPid = req.args.int("pid").map { pid_t($0) }
primeLensTargetWindow(pid: actionPid)

guard let pid = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("click by pixel requires `pid` — without it we can't route the event without moving the real cursor. Call get_app_state first, or pass pid explicitly.")
}

guard let p = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("visual refs (v*) require pid")
}

guard let pid = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("type_text requires `pid` — without it we can't route the event without affecting the user's real cursor context.")
}

guard let pid = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("press_key requires `pid`.")
}

guard let pid = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("perform_secondary_action by pixel requires `pid`.")
}

guard let pid = req.args.int("pid").map({ pid_t($0) }) else {
    throw CUError.invalidArg("drag requires `pid` — CGEvent dispatch without a pid would move the real cursor.")
}
```

**修复**：  
系统在 `Daemon` 中引入统一的 `resolveActionPid(_ req: Request) -> pid_t?`，让所有 mutating handler 使用一致的目标解析逻辑：优先读取显式 `pid`，若没有则尝试根据 `bundle` 查找正在运行的应用并返回其 `processIdentifier`。

这次修复的价值在于把“目标解析”从分散的参数读取，升级为统一的动作前置步骤。它不仅提高了可用性，也降低了不同 handler 行为不一致的风险。

```typescript
// 修复代码
primeLensTargetWindow(pid: resolveActionPid(req))

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("click by pixel requires either `pid` or `bundle` of a running app — without a target we'd have to post globally and move the real cursor.")
}

guard let p = resolveActionPid(req) else {
    throw CUError.invalidArg("visual refs (v*) require `pid` or `bundle`")
}

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("type_text requires `pid` or `bundle` of a running app.")
}

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("press_key requires `pid` or `bundle` of a running app.")
}

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("perform_secondary_action by pixel requires `pid` or `bundle`.")
}

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("drag requires `pid` or `bundle` of a running app.")
}

private func resolveActionPid(_ req: Request) -> pid_t? {
    if let p = req.args.int("pid").map({ pid_t($0) }), p > 0 { return p }
    if let bundle = req.args.str("bundle") {
        if let app = try? AXBridge.resolveApp(bundle: bundle, pid: nil) {
            return app.processIdentifier
        }
    }
    return nil
}
```

---

### 问题 3: `bundle` 只能解析运行中应用，未覆盖“目标应用未启动”的真实调用场景

**文件**: `computer-use/src/Daemon.swift`

**问题**：  
第二阶段修复后，系统已经能从 `bundle` 解析出 `pid`，但前提是该应用已经在运行。如果用户只传 `bundle` 且目标应用尚未启动，则 `resolveActionPid` 返回 `nil`，操作继续失败。

这使得系统在用户视角下表现出不一致行为：

- `get_app_state(bundle)` 可能会自动启动应用；
- 但 `click(bundle, x, y)` 却要求调用方先手动启动或先调用一次 `get_app_state`。

这种 API 语义不一致会显著增加模型编排复杂度，也会导致“明明给了正确 bundle 却仍报 target not found”的困惑。

```typescript
// 问题代码
private func resolveActionPid(_ req: Request) -> pid_t? {
    if let p = req.args.int("pid").map({ pid_t($0) }), p > 0 { return p }
    if let bundle = req.args.str("bundle") {
        if let app = try? AXBridge.resolveApp(bundle: bundle, pid: nil) {
            return app.processIdentifier
        }
    }
    return nil
}
```

**修复**：  
修复后，`resolveActionPid` 在 `bundle` 已提供但应用未运行时，会后台启动目标应用（`activates: false`），等待其注册进程后返回新的 `pid`。这使得“给定 bundle 即可完成动作”成为统一语义，避免调用方必须拆成“open + get_app_state + click”三段式 orchestration。

同时，后台启动不抢占前台焦点，继续遵守“不打扰用户当前工作流”的约束。

```typescript
// 修复代码
private func resolveActionPid(_ req: Request) -> pid_t? {
    if let p = req.args.int("pid").map({ pid_t($0) }), p > 0 { return p }
    guard let bundle = req.args.str("bundle") else { return nil }
    if let app = try? AXBridge.resolveApp(bundle: bundle, pid: nil) {
        return app.processIdentifier
    }
    // Bundle given but app not running — launch it in the BACKGROUND
    // (no foreground activation) and resolve again. Matches
    // get_app_state's auto-launch semantics so every action that
    // names a bundle "just works" the same way.
    if let app = try? runAsync({ try await AXBridge.launchApp(bundle: bundle, activates: false) }) {
        // Give the app a beat to register its pid before we hand it to
        // CGEventPostToPid. 400ms is typically enough for a cold CEF
        // launch to have a pid even before its window appears.
        Thread.sleep(forTimeInterval: 0.4)
        return app.processIdentifier
    }
    return nil
}
```

---

### 问题 4: AX 元素引用仅依赖对象存活，缺少失效后的等价元素重定位能力

**文件**: `computer-use/src/AXBridge.swift`, `computer-use/src/ElementStore.swift`

**问题**：  
系统原先通过 `ElementStore` 把快照中的 `AXUIElement` 注册为 opaque ref（如 `e1`, `e2`），并在动作执行前做一次便宜的 liveness 检查。如果 `AXUIElementCopyAttributeValue` 返回 `.invalidUIElement`，则直接抛出 `ref_stale`。

这一策略在静态 UI 中有效，但在真实应用中，大量常见操作都会导致元素被销毁并重建，例如：

- 列表滚动或排序
- 对话框开关
- 虚拟列表重渲染
- 标签页切换
- Electron / CEF / WebView 内部重建可访问性树

在这些情况下，“逻辑上还是同一个按钮或同一行”，但底层对象句柄已变。系统没有保留足够的身份信息来重新定位它，只能让代理重新快照，导致操作中断和额外轮次消耗。

```typescript
// 问题代码
let ref = store.register(el, snapshotId: snapId, pid: pid)

if err == .invalidUIElement { throw CUError.refStale(ref) }

struct Entry {
    let element: AXUIElement
    let snapshotId: String
    let pid: pid_t
}

func register(_ element: AXUIElement, snapshotId: String, pid: pid_t) -> String {
    lock.lock(); defer { lock.unlock() }
    for (ref, entry) in table {
        if entry.pid == pid, CFEqual(entry.element, element), !currentSnapshotRefs.contains(ref) {
            table[ref] = Entry(element: element, snapshotId: snapshotId, pid: pid)
            currentSnapshotRefs.insert(ref)
            return ref
        }
    }
    counter += 1
    let ref = "e\(counter)"
    table[ref] = Entry(element: element, snapshotId: snapshotId, pid: pid)
    currentSnapshotRefs.insert(ref)
    return ref
}
```

**修复**：  
修复分两部分：

1. **在快照阶段捕获元素描述符**  
   在 `AXBridge.walk` 中，系统除了采集显示信息外，还记录一组可用于重识别的 descriptor：`role`、`subrole`、`identifier`、`title`、`roleDescription`、最近 8 层父角色链。

2. **在元素失效时按描述符重查并静默重绑**  
   当 liveness 检查命中 `.invalidUIElement` 时，`resolveRef` 不再立刻抛错，而是调用 `store.refetchByDescriptor(ref)`。搜索在当前应用树内进行，带有深度上限、访问预算和“出现两个及以上匹配立即停止”的保守策略：
   - 恰好 1 个匹配：自动重绑并继续；
   - 0 个匹配：视为元素确实消失；
   - ≥2 个匹配：视为歧义，拒绝猜测，仍返回 `ref_stale`。

这是一次典型的“从对象身份迁移到逻辑身份”的可靠性升级。

```typescript
// 修复代码
let identifier = (try? copyAttr(el, kAXIdentifierAttribute)) as? String

let chain = Array(parentRoles.suffix(8))
let descriptor = ElementDescriptor(
    role: role, subrole: subrole,
    title: title.flatMap(nonEmpty),
    identifier: identifier.flatMap(nonEmpty),
    roleDescription: roleDesc.flatMap(nonEmpty),
    parentRoles: chain
)

let ref = store.register(el, snapshotId: snapId, pid: pid, descriptor: descriptor)

if err == .invalidUIElement {
    if let fresh = store.refetchByDescriptor(ref) {
        return fresh
    }
    throw CUError.refStale(ref)
}

struct ElementDescriptor: Equatable, Hashable {
    let role: String
    let subrole: String?
    let title: String?
    let identifier: String?
    let roleDescription: String?
    let parentRoles: [String]
}

struct Entry {
    var element: AXUIElement
    let snapshotId: String
    let pid: pid_t
    let descriptor: ElementDescriptor?
}

func register(
    _ element: AXUIElement,
    snapshotId: String,
    pid: pid_t,
    descriptor: ElementDescriptor? = nil
) -> String {
    lock.lock(); defer { lock.unlock() }
    for (ref, entry) in table {
        if entry.pid == pid, CFEqual(entry.element, element), !currentSnapshotRefs.contains(ref) {
            table[ref] = Entry(
                element: element, snapshotId: snapshotId, pid: pid,
                descriptor: descriptor ?? entry.descriptor
            )
            currentSnapshotRefs.insert(ref)
            return ref
        }
    }
    counter += 1
    let ref = "e\(counter)"
    table[ref] = Entry(
        element: element, snapshotId: snapshotId, pid: pid,
        descriptor: descriptor
    )
    currentSnapshotRefs.insert(ref)
    return ref
}

func refetchByDescriptor(_ ref: String) -> Entry? {
    lock.lock(); defer { lock.unlock() }
    guard let entry = table[ref], let desc = entry.descriptor else { return nil }

    let appRoot = AXUIElementCreateApplication(entry.pid)
    var matches: [AXUIElement] = []
    var stack: [(AXUIElement, Int, [String])] = [(appRoot, 0, [])]
    var visited = 0
    while let (el, depth, roleChain) = stack.popLast() {
        visited += 1
        if visited > 200 { break }
        if matchesDescriptor(el, desc, parentRoles: roleChain) {
            matches.append(el)
            if matches.count >= 2 { break }
        }
        if depth >= 12 { continue }
        var raw: CFTypeRef?
        let err = AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &raw)
        guard err == .success, let kids = raw as? [AXUIElement] else { continue }
        let myRole = (readAttr(el, kAXRoleAttribute) as? String) ?? ""
        let nextChain = roleChain + [myRole]
        for c in kids {
            stack.append((c, depth + 1, nextChain))
        }
    }
    guard matches.count == 1 else { return nil }
    let fresh = Entry(
        element: matches[0], snapshotId: entry.snapshotId, pid: entry.pid,
        descriptor: desc
    )
    table[ref] = fresh
    return fresh
}
```

---

### 问题 5: 坐标转换和视觉引用等上层能力没有统一依赖“已解析的目标 pid”

**文件**: `computer-use/src/Daemon.swift`

**问题**：  
除直接事件投递外，一些辅助能力也依赖目标 `pid`，例如：

- `primeLensTargetWindow(pid:)`
- 视觉引用 `v*` 的解析
- 基于截图坐标到目标窗口坐标的转换 `translateScreenshotCoord(pid:...)`

在早期实现中，这些流程有的读取 `pid`，有的对 `pid` 缺失做条件分支，导致“同一个动作链中，不同阶段对目标身份的要求不一致”。例如在 `drag` 中，坐标转换曾写成：

```typescript
// 问题代码
if let p = pid, let t = translateScreenshotCoord(pid: p, x: fx, y: fy) {
    return CGPoint(x: t.0, y: t.1)
}

if let p = pid, let t = translateScreenshotCoord(pid: p, x: tx, y: ty) {
    return CGPoint(x: t.0, y: t.1)
}
```

这类写法表明系统仍然默认“pid 可能没有”，而不是把“先解析出可靠目标，再执行动作链各步骤”作为统一原则。

**修复**：  
修复后，`drag` 在进入具体逻辑前先通过 `resolveActionPid(req)` 获得确定的 `pid`，后续坐标转换与投递全部围绕该 `pid` 执行，不再存在可选路径。`primeLensTargetWindow` 也统一走 `resolveActionPid(req)`。

```typescript
// 修复代码
primeLensTargetWindow(pid: resolveActionPid(req))

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("drag requires `pid` or `bundle` of a running app.")
}

if let t = translateScreenshotCoord(pid: pid, x: fx, y: fy) {
    return CGPoint(x: t.0, y: t.1)
}

if let t = translateScreenshotCoord(pid: pid, x: tx, y: ty) {
    return CGPoint(x: t.0, y: t.1)
}
```

这说明最终修复不仅是“补一个参数”，而是把“目标解析”提升为所有下游流程共同依赖的先决条件。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `afad6037` | fix(computer-use): pid is compile-time mandatory everywhere |
| `537b3384` | fix(computer-use): auto-resolve bundle → pid so action calls can omit pid |
| `ef424357` | fix(computer-use): auto-launch target app when bundle given but not running |
| `4a7f9b70` | feat(computer-use): descriptor-based element refetch |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **真实光标被影响风险** | 严重 | 在缺失 `pid` 的设计下，事件存在退回全局 HID 路径的结构性风险，可能移动真实鼠标或干扰用户当前前台操作 |
| **动作调用失败** | 高 | 用户仅传 `bundle` 执行 `click`、`drag`、`type_text`、`press_key`、`perform_secondary_action` 时，系统会错误拒绝请求 |
| **冷启动场景失败** | 高 | 目标应用未运行时，即使 `bundle` 正确，动作仍会失败，要求额外编排启动与状态获取步骤 |
| **元素引用过期** | 中-高 | 快照后的元素在 UI 重绘后失效，导致大量 `ref_stale`，代理必须重新快照才能继续 |
| **自动化成功率下降** | 中 | 由于目标解析和引用稳定性不足，多步任务更容易在中途断裂 |
| **模型提示复杂化** | 中 | 上层模型必须显式维护 `pid`、预先启动应用、频繁重新 `snap`，增加了工具使用难度与 token 消耗 |

## 经验教训

### 1. 关键安全边界必须由类型系统而非调用约定保证

当某个参数缺失会导致行为从“安全路径”退化为“危险路径”时，不能依赖调用方记住传参，也不能依赖运行时兜底。应直接在 API 设计上使错误用法无法编译或无法构造。

本次事故中，`pid` 不仅是一个业务参数，它实际上是“事件投递安全边界”的一部分。将其设计为可选，就是把安全边界变成了软约束。

**行动项**: 审查所有可能影响真实输入设备、前台焦点、系统级副作用的接口，将关键上下文参数提升为类型层强约束。

### 2. 上层工具接口要以“模型可自然提供的信息”为中心设计

模型和自动化代理通常知道的是应用 `bundle`、窗口内容、视觉位置，而不是底层运行时 `pid`。如果工具接口要求模型频繁提供不自然、易失、额外查找的参数，系统即使技术上正确，也会在实践中表现为难用和高失败率。

本次修复说明：底层需要 `pid`，但上层不应强迫模型显式管理 `pid`。正确做法是系统在动作入口统一完成目标解析与必要的应用启动。

**行动项**: 为所有 mutating tool 建立统一的 target-resolution 规范：优先 `pid`，其次 `bundle`，必要时自动冷启动，并保持语义一致。

### 3. 引用系统不能假设 UI 对象稳定，必须支持“逻辑身份”恢复

桌面 UI、WebView、Electron、虚拟列表等场景中，元素对象频繁被销毁重建是常态。单纯依赖对象句柄是否存活，会让自动化系统在真实环境中变得脆弱。

本次 descriptor-based refetch 体现了一条重要原则：**快照引用应该绑定逻辑身份，而不仅是一次性的底层句柄**。但同时又必须在歧义场景中坚持保守，不得“猜一个最像的”继续操作。

**行动项**: 为所有可缓存 UI 引用建立“唯一重定位 / 歧义拒绝”的一致策略，并补充覆盖动态 UI 的集成测试。

### 4. API 语义一致性比单点功能更重要

如果 `get_app_state(bundle)` 会自动启动应用，而 `click(bundle, x, y)` 不会，调用方将不得不记忆一套复杂且不稳定的工具规则。模型非常容易在这种不一致中产生错误规划。

**行动项**: 统一所有 tool 对 `bundle` 的处理语义，避免某些命令可自动补全目标，而另一些命令必须手工补齐。

## 预防措施

### 短期
- [ ] 为 `click` / `drag` / `type_text` / `press_key` / `perform_secondary_action` 增加集成测试，覆盖仅传 `bundle`、传 `pid`、应用未运行三类场景
- [ ] 增加回归测试，断言代码库中不存在 `event.post(tap:)` 或其他全局 HID 投递路径
- [ ] 为视觉引用 `v*` 与坐标转换路径增加目标解析一致性测试，确保全部通过 `resolveActionPid`
- [ ] 增加 `ref_stale` 观测指标，区分“0 匹配”“多匹配”“无 descriptor”三类失败原因
- [ ] 为 descriptor-based refetch 增加动态 UI smoke test，覆盖列表重排、弹窗重建、标签页切换场景

### 长期
- [ ] 将“目标应用解析”抽象为独立的 TargetResolver 层，统一处理 `pid` / `bundle` / 冷启动 / 前台保护 / 窗口上下文
- [ ] 为 AX 引用系统补充更完整的身份模型与可观测性，包括重绑成功率、歧义率、平均搜索深度
- [ ] 评估引入 AXObserver 或事件驱动的失效感知机制，减少被动 refetch 带来的搜索成本
- [ ] 建立面向模型工具设计的 API 评审规范，要求所有工具在“自然输入参数”“一致语义”“失败恢复”三个维度通过评审
- [ ] 在 CI 中增加静态检查，禁止新增可选 `pid` 的事件分发接口

## 相关文档

- `computer-use/src/EventDispatch.swift` - 事件投递与焦点保护的核心实现
- `computer-use/src/Daemon.swift` - MCP 动作入口、目标 `pid` 解析、应用自动启动逻辑
- `computer-use/src/AXBridge.swift` - AX 树遍历、像素点击/拖拽桥接、元素解析
- `computer-use/src/ElementStore.swift` - 元素引用存储、descriptor 捕获与失效后重绑机制