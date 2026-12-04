# Postmortem: 电脑控制在 iPhone Mirroring 下的文本输入修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-130 |
| **严重级别** | P1 - 高优先级功能故障（核心能力受损，但不涉及数据泄漏） |
| **影响范围** | 所有通过 `computer-use` 在 macOS 上操作 **iPhone Mirroring（`com.apple.ScreenContinuity`）** 并尝试执行文本输入的用户；部分依赖特殊输入桥接或真实按键窗口语义的应用也存在潜在影响 |
| **发生时间** | 2026-05-17 03:55 ~ 2026-05-17 04:27 |
| **持续时间** | 约 32 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在 `computer-use` 的文本输入能力中，系统原先主要依赖两类输入路径：  
1. 通过 AX（Accessibility）直接向可编辑控件写入文本  
2. 通过 Unicode CGEvent 向目标进程投递字符事件  

这一设计对多数原生桌面应用有效，但对 **iPhone Mirroring** 这一类“远程输入桥接”应用并不成立。该类应用并不是普通的本地文本控件宿主，而是将键盘输入转发到远端设备或桥接会话，因此：

- **按 pid 投递的 Unicode 文本事件可能被忽略**
- **没有真实 key window / 真实按键语义时，输入不会生效**
- **尝试通过剪贴板粘贴绕过时，又会引入前台激活、焦点恢复、剪贴板污染等副作用**

用户层面表现为：AI 已经成功定位到 iPhone Mirroring 窗口、完成点击聚焦，但执行 `type_text` 后 **界面上没有任何文字输入**，或者输入方式依赖前台切换，带来不稳定、闪烁和行为不一致。由于 `computer-use` 文本输入是自动化工作流的基础动作，该问题会直接导致 iPhone Mirroring 场景下的消息发送、搜索、登录、设置修改等任务中断。

本次事故共经历两次修复：  
- 第一次修复尝试为 iPhone Mirroring 增加 **clipboard paste 前台粘贴兜底路径** 与 `input_method` 参数扩展；
- 第二次修复进一步确认根因并不只是“Unicode 事件无效”，而是该场景更依赖 **物理按键事件（physical key events）** 和 **真实 key window**，因此重构输入栈，引入基于当前键盘布局翻译的物理按键派发，并将文本输入路径拆分为 `auto / physical / unicode / ax` 四种明确模式。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-17 03:55 | 首次修复：为 iPhone Mirroring 文本输入增加特殊支持，支持 `bundle` / `ref` / `input_method`，并尝试使用前台剪贴板粘贴兜底 | `24546332` |
| 2026-05-17 04:27 | 主要修复：引入 physical key events，按当前键盘布局生成真实按键序列，替代对 iPhone Mirroring 不稳定的剪贴板方案 | `0fce3adb` |

## 根因分析

### 核心问题：将“文本输入”抽象为单一能力，忽略了不同目标应用的输入语义差异

系统最初假设“只要目标控件已聚焦，就可以统一通过 AX 写入或 Unicode 事件完成文本输入”。这一抽象对标准 AppKit / Electron / WebView 应用大多可行，但对 iPhone Mirroring 这类输入桥接应用并不适用。

本质上，`type_text` 实际包含至少三种完全不同的语义：

1. **控件值写入**：直接给 AX 元素设值，适合标准文本框
2. **字符注入**：按 Unicode 字符发送事件，适合本地文本系统
3. **真实键盘输入**：按键码 + 修饰键，依赖当前键盘布局和 key window，适合远程桥接/虚拟化输入场景

本次事故的根因，就是系统在接口层与实现层都没有明确区分这三者，导致 iPhone Mirroring 被错误地走到了不兼容的输入路径上。

---

### 问题 1: `type_text` 目标解析能力不足，无法以 `ref` 或显式输入方式描述真实意图

**文件**: `computer-use/src/Daemon.swift`

**问题**：原始实现要求 `type_text` 必须提供 `pid` 或 `bundle`，并默认调用统一的 `EventDispatch.typeText`。这意味着：
- 不能仅通过已发现的 AX `ref` 直接对控件执行输入
- 不能让调用方声明“我希望用 AX / Unicode / 剪贴板 / 物理键盘中的哪一种方式”
- `type_text` 被错误地限制在“目标应用级别”的输入，而不是“目标控件 + 输入方法”的组合

```typescript
// 问题代码
guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("type_text requires `pid` or `bundle` of a running app.")
}
let settleMs = req.args.int("settle_ms") ?? 600
try EventDispatch.typeText(text, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["typed": true, "length": text.count]
```

**修复**：第一次修复中扩展了 `type_text` 的参数模型：
- 支持 `ref`
- 支持 `input_method`
- `auto` 模式优先用 AX（当 `ref` 存在时）
- 支持按 `bundle` 判断 iPhone Mirroring 并走特殊路径

```typescript
// 修复代码
let inputMethod = (req.args.str("input_method") ?? "auto").lowercased()
guard ["auto", "unicode", "keyboard", "cg_event", "clipboard", "paste", "foreground_paste", "ax"].contains(inputMethod) else {
    throw CUError.invalidArg("input_method must be auto|unicode|clipboard|ax")
}
let settleMs = req.args.int("settle_ms") ?? 600
let show = req.args.bool("show_cursor") ?? true

if let ref = req.args.str("ref"), inputMethod == "auto" || inputMethod == "ax" {
    let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
    try AXBridge.type(ref: ref, text: text, replace: false, store: store, showCursor: show)
    settlePostlude(settleTok, budgetMs: settleMs)
    return ["typed": true, "length": text.count, "method": "ax_ref"]
}

guard let pid = resolveActionPid(req) else {
    throw CUError.invalidArg("type_text requires `pid`, `bundle`, or `ref`.")
}
let bundle = req.args.str("bundle") ?? NSRunningApplication(processIdentifier: pid)?.bundleIdentifier
let useClipboard = ["clipboard", "paste", "foreground_paste"].contains(inputMethod) ||
    (inputMethod == "auto" && bundle == "com.apple.ScreenContinuity")
```

第二次修复中继续收敛参数模型，明确从“clipboard 特判”转向“physical key events”：

```typescript
// 修复代码
let inputMethod = (req.args.str("input_method") ?? "auto").lowercased()
guard ["auto", "physical", "keyboard", "unicode", "cg_event", "ax"].contains(inputMethod) else {
    throw CUError.invalidArg("input_method must be auto|physical|unicode|ax")
}
```

这一步的意义在于：**把“输入方式”从隐式实现细节提升为协议级能力**，使上层能够精确表达意图，也为后续 playbook 和自动策略提供依据。

---

### 问题 2: 错误假设 Unicode CGEvent 足以覆盖远程输入桥接场景

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：原来的 `typeText` 直接把文本拆成 Unicode 标量，再通过 `keyboardSetUnicodeString` 投递 CGEvent。该方式绕过物理键盘布局，对 emoji、非美式键盘输入很友好，但它依赖目标应用的文本系统能正确消费 Unicode payload。对于 iPhone Mirroring 这类桥接场景，这个前提不成立。

```typescript
// 问题代码
/// Type literal text by decomposing it into unicode scalars and posting
/// CGEvent keyboard events with `keyboardSetUnicodeString`. This bypasses
/// the physical layout, so non-US layouts and emoji all work.
static func typeText(_ text: String, pid: pid_t) throws {
```

**修复**：第二次修复将 `typeText` 改为“优先 physical，失败再 fallback 到 unicode”的组合策略，同时显式拆分出 `typePhysicalText` 和 `typeUnicodeText`：

```typescript
// 修复代码
/// Type literal text using Codex-style physical key events where possible:
/// translate each character through the current keyboard layout, briefly
/// make the target window key, then post keyCode down/up pairs to the pid.
/// If the layout cannot produce a character, fall back to Unicode payload
/// events so existing non-ASCII desktop-app input keeps working.
static func typeText(_ text: String, pid: pid_t) throws {
    if let presses = try? KeyboardLayoutTranslator.keyPresses(for: text) {
        try typeKeyPresses(presses, pid: pid)
        return
    }
    try typeUnicodeText(text, pid: pid)
}

static func typePhysicalText(_ text: String, pid: pid_t) throws {
    let presses = try KeyboardLayoutTranslator.keyPresses(for: text)
    try typeKeyPresses(presses, pid: pid)
}

static func typeUnicodeText(_ text: String, pid: pid_t) throws {
```

这个改动说明根因不仅是“某个 app 的兼容性 bug”，而是 **文本输入抽象选错了默认模型**。  
对桥接型应用，真正需要的是“像真人键盘一样按键”，不是“像文本系统一样送字符”。

---

### 问题 3: 第一次修复选择了剪贴板粘贴兜底，但该方案依赖前台激活且副作用较大

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：第一次修复尝试通过剪贴板将文本写入系统 pasteboard，并模拟全局 `Cmd-V` 粘贴到 iPhone Mirroring。这个方案理论上可绕过 per-pid Unicode 事件失效问题，但存在明显缺点：
- 必须让目标应用成为前台
- 会临时污染用户剪贴板
- 需要复杂的快照与恢复逻辑
- 与系统已有的防抢焦点机制存在张力
- 如果目标应用无法真正成为 frontmost，则整体失败

```typescript
// 问题代码（第一次修复引入，但事实证明不是最终正确方向）
static func pasteTextViaClipboard(_ text: String, pid: pid_t) throws {
    guard let target = NSRunningApplication(processIdentifier: pid) else {
        throw CUError.appNotFound("pid=\(pid)")
    }

    _ = FocusStealPreventer.releaseAll()
    FocusStealPreventer.allowActivation(pid: pid, for: 2.0)

    let originalFrontPid = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
    let pasteboard = NSPasteboard.general
    let snapshot = PasteboardSnapshot.capture(from: pasteboard)
    var restoreIfUnchanged: Int?

    defer {
        if let expected = restoreIfUnchanged, pasteboard.changeCount == expected {
            snapshot.restore(to: pasteboard)
        }
        if originalFrontPid > 0 && originalFrontPid != pid {
            _ = restoreFrontProcess(pid: originalFrontPid)
        }
    }

    if originalFrontPid != pid {
        if !target.activate(options: [.activateIgnoringOtherApps]) {
            _ = restoreFrontProcess(pid: pid)
        }
        Thread.sleep(forTimeInterval: 0.18)
    }

    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else {
        throw CUError.actionUnsupported("clipboard paste (target app could not become frontmost)")
    }

    pasteboard.clearContents()
    guard pasteboard.setString(text, forType: .string) else {
        throw CUError.internalError("failed to write text to pasteboard")
    }
    restoreIfUnchanged = pasteboard.changeCount

    try postKeyCodeGlobally(0x09, flags: [.maskCommand]) // Cmd-V
    Thread.sleep(forTimeInterval: 0.35)
}
```

**修复**：第二次修复彻底删除了剪贴板兜底路径，改为通过物理按键事件解决兼容性问题，从而避免前台切换和剪贴板副作用：

```typescript
// 修复代码
if ["unicode", "cg_event"].contains(inputMethod) {
    try EventDispatch.typeUnicodeText(text, pid: pid)
    settlePostlude(settleTok, budgetMs: settleMs)
    return ["typed": true, "length": text.count, "method": "unicode_events"]
}
if ["physical", "keyboard"].contains(inputMethod) {
    try EventDispatch.typePhysicalText(text, pid: pid)
    settlePostlude(settleTok, budgetMs: settleMs)
    return ["typed": true, "length": text.count, "method": "physical_key_events"]
}

try EventDispatch.typeText(text, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["typed": true, "length": text.count, "method": "auto_key_events"]
```

这说明第一次修复虽然缩小了问题范围，但仍是“症状规避”，不是“语义正确”的根治方案。

---

### 问题 4: 焦点保护机制默认避免激活目标窗口，但某些输入场景恰恰需要短暂 key window

**文件**: `computer-use/src/EventDispatch.swift`, `computer-use/src/FocusStealth.swift`

**问题**：系统为了避免自动化操作造成窗口闪烁和抢焦点，采用了严格的 `FocusStealPreventer` / `PreserveFrontmostWatcher` 保护模型。原有注释甚至明确强调：不要调用 `makeWindowKeyWithoutActivating`。这对背景点击、AX 操作是正确的，但对“需要真实按键焦点”的文本输入场景则过于保守。

```typescript
// 问题代码
// INTENTIONALLY NO `makeWindowKeyWithoutActivating` call here.
// `SetFrontProcessWithOptions(psn, kSetFrontProcessFrontWindowOnly)`
// makes target's frontmost window key, which lights up target's
// traffic lights and causes AppKit inside target to fire
// activation-adjacent side effects (NSApp.isActive flips true
// in target's process, even though OS frontmost is unchanged).
```

同时，前台保护观察器在看到目标 app 激活时会立即尝试恢复原前台，缺乏“此次激活是系统允许的输入行为”的豁免能力。

```typescript
// 问题代码
guard let app = notif.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication else { return }
if app.processIdentifier != self.preservePid {
```

**修复**：第一次修复先为焦点守卫增加了“临时允许激活”的白名单机制，给需要短暂获得 key window 的场景留出通道：

```typescript
// 修复代码
if FocusStealPreventer.isActivationTemporarilyAllowed(app.processIdentifier) { return }
if app.processIdentifier != self.preservePid {
```

并在防抢焦点器中加入时效型放行：

```typescript
// 修复代码
private static var temporarilyAllowedActivations: [pid_t: Date] = [:]

static func allowActivation(pid: pid_t, for seconds: TimeInterval) {
    lock.lock(); defer { lock.unlock() }
    temporarilyAllowedActivations[pid] = Date().addingTimeInterval(seconds)
}

static func isActivationTemporarilyAllowed(_ pid: pid_t) -> Bool {
    lock.lock(); defer { lock.unlock() }
    return hasTemporaryAllowanceLocked(pid, now: Date())
}
```

第二次修复进一步把“何时允许短暂 key focus”限定到物理按键派发内部，而不是在通用包装器里一刀切启用：

```typescript
// 修复代码
FocusStealPreventer.allowActivation(pid: pid, for: 2.0)
_ = makeWindowKeyWithoutActivating(pid: pid)
RunLoop.main.run(until: Date().addingTimeInterval(0.001))
```

并同步修正文档化约束：

```typescript
// 修复代码
// This wrapper does not make the target key by default. Specific
// keyboard helpers may briefly opt into CPS key-focus inside `body`
// after calling FocusStealPreventer.allowActivation(pid:for:), which
// keeps the click path at zero activation while still supporting apps
// that require a real key window for text input.
```

这一修复非常关键：它把“避免抢焦点”与“支持真实按键输入”从互斥关系，改成了**按动作语义选择性放行**。

---

### 问题 5: 缺少“物理键盘布局翻译”能力，导致无法稳定模拟真实键盘输入

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：即使系统决定改用真实按键事件，也不能简单把字符硬编码为 keyCode。因为真实输入依赖当前系统键盘布局、Shift/Option 修饰符组合，以及字符到物理键位的动态映射。没有这层翻译，physical input 无法覆盖通用文本场景。

第二次修复前，系统并不存在这一层抽象。

**修复**：新增 `KeyboardLayoutTranslator`，使用 Carbon/TIS/UCKeyboardLayout 基于当前输入源生成按键序列：

```typescript
// 修复代码
import Carbon
```

```typescript
// 修复代码
enum KeyboardLayoutTranslator {
    struct KeyPress {
        let keyCode: CGKeyCode
        let flags: CGEventFlags
    }

    private struct ModifierCandidate {
        let carbonState: UInt32
        let flags: CGEventFlags
    }

    private static let modifierCandidates: [ModifierCandidate] = [
        ModifierCandidate(carbonState: 0, flags: []),
        ModifierCandidate(carbonState: UInt32(shiftKey >> 8), flags: [.maskShift]),
        ModifierCandidate(carbonState: UInt32(optionKey >> 8), flags: [.maskAlternate]),
        ModifierCandidate(carbonState: UInt32((shiftKey | optionKey) >> 8), flags: [.maskShift, .maskAlternate]),
    ]

    static func keyPresses(for text: String) throws -> [KeyPress] {
        guard !text.isEmpty else { return [] }
        guard let source = TISCopyCurrentKeyboardLayoutInputSource()?.takeRetainedValue() else {
            throw CUError.internalError("Unable to get current keyboard layout.")
        }
        guard let rawLayoutData = TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData) else {
            throw CUError.internalError("Unable to get keyboard layout data.")
        }
```

并通过 `typeKeyPresses` 实际向目标 pid 发送按下/抬起事件：

```typescript
// 修复代码
private static func typeKeyPresses(_ presses: [KeyboardLayoutTranslator.KeyPress], pid: pid_t) throws {
    try withFocusPreserved(activating: pid) {
        guard let src = CGEventSource(stateID: .combinedSessionState) else {
            throw CUError.internalError("CGEventSource creation failed")
        }

        FocusStealPreventer.allowActivation(pid: pid, for: 2.0)
        _ = makeWindowKeyWithoutActivating(pid: pid)
        RunLoop.main.run(until: Date().addingTimeInterval(0.001))

        for press in presses {
            guard
                let down = CGEvent(keyboardEventSource: src, virtualKey: press.keyCode, keyDown: true),
                let up = CGEvent(keyboardEventSource: src, virtualKey: press.keyCode, keyDown: false)
            else {
                throw CUError.internalError("CGEvent creation failed (physical text)")
            }
            if !press.flags.isEmpty {
                down.flags = press.flags
                up.flags = press.flags
            }
            post(down, toPid: pid)
            post(up, toPid: pid)
            usleep(4_000)
        }
    }
}
```

这一步解决的是架构能力缺口，而非单点兼容问题。它为后续更多“只接受真实按键”的应用场景建立了通用基础设施。

---

### 问题 6: 上下游协议、CLI 与 playbook 对新输入语义暴露不足

**文件**: `bin/alma`, `computer-use/src/MCPServer.swift`, `electron/mcp-servers/computer-use.ts`

**问题**：即使底层支持新的输入策略，如果 CLI、MCP schema、Electron tool 层没有同步暴露，AI 和开发者也无法显式使用新能力，系统只能依赖隐式特判，增加不透明性和调试难度。

第一次修复前，CLI 只接受简单文本 + pid；MCP 描述也强调“CGEvent keystroke text entry”，这会误导调用方。

```typescript
// 问题代码
if (text === undefined) { console.error('Usage: alma cu type_text <text> [--pid=N]'); process.exit(1); }
```

```typescript
// 问题代码
description: "Type a string into the currently-focused element of an app. Uses AX setValue where possible; synthesises keystrokes otherwise.",
```

```typescript
// 问题代码
description:
    'Keystroke text entry via CGEvent. Target must already have keyboard focus — click it first. ' +
    'Supports non-US layouts and emoji. Returns a post-action screenshot.',
```

**修复**：两次修复中持续补齐协议层：
- CLI 支持 `--bundle` / `--ref` / `--input-method`
- MCP schema 增加 `input_method`
- Electron server 文案明确 `auto` 的行为
- iPhone Mirroring 加入专用 playbook

```typescript
// 修复代码
if (text === undefined) { console.error('Usage: alma cu type_text <text> [--pid=N] [--bundle=ID] [--ref=eN] [--input-method=auto|physical|unicode|ax]'); process.exit(1); }
const body = { text };
const p = flag('pid'); if (p) body.pid = parseInt(p, 10);
const b = flag('bundle'); if (b) body.bundle = b;
const r = flag('ref'); if (r) body.ref = r;
const m = flag('input-method') || flag('input_method'); if (m) body.input_method = m;
```

```typescript
// 修复代码
description: "Type a string into the currently-focused element of an app. Auto mode uses AX insertion for refs, clipboard paste for iPhone Mirroring, and Unicode keystrokes otherwise.",
inputSchema: jsonObject(properties: [
    "text": ["type": "string"],
    "pid": ["type": "integer"],
    "bundle": ["type": "string"],
    "ref": ["type": "string", "description": "Optional AX ref of the target text field"],
    "input_method": ["type": "string", "enum": ["auto", "unicode", "clipboard", "ax"], "description": "auto, unicode, clipboard, or ax"],
], required: ["text"])
```

第二次修复后更新为 physical 模式：

```typescript
// 修复代码
description:
    'Text entry into the target app. By default this uses AX insertion when ref is provided, ' +
    'a foreground clipboard paste for iPhone Mirroring, and Unicode CGEvents otherwise. ' +
    'Target must already have keyboard focus — click it first. Returns a post-action screenshot.',
inputSchema: {
    text: z.string(),
    ref: z.string().optional().describe('Optional text-field ref from get_app_state. When present, auto mode inserts via AX instead of keystrokes.'),
    input_method: z
        .enum(['auto', 'unicode', 'clipboard', 'ax'])
        .optional()
        .describe('auto (default), unicode CGEvents, foreground clipboard paste, or AX insertion when ref is provided.'),
    ...targetShape,
},
```

尽管文案在两个提交之间也经历了快速演进，但整体方向是正确的：**把输入策略从内部魔法变成可声明、可观察、可调试的接口能力**。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `24546332` | fix(computer-use): support iPhone Mirroring text input |
| `0fce3adb` | fix(computer-use): type text with physical key events |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **文本输入失败** | 高 | 在 iPhone Mirroring 中执行 `type_text` 后无任何字符出现，导致任务无法继续 |
| **自动化任务中断** | 高 | 搜索、聊天输入、表单填写、登录验证码输入等依赖文本输入的流程无法完成 |
| **输入方式不稳定** | 中 | 不同应用对 Unicode 事件、AX、前台粘贴的兼容性不一致，导致行为不可预测 |
| **焦点/前台副作用** | 中 | 剪贴板粘贴方案需要短暂激活目标应用，可能带来窗口闪烁或前台切换 |
| **剪贴板污染风险** | 中 | 首次修复中的粘贴兜底路径会短暂改写系统剪贴板，虽然有恢复逻辑，但仍存在边界风险 |
| **开发与调试复杂度上升** | 中 | 上层调用方在缺少明确 `input_method` 概念时难以定位是聚焦问题、事件投递问题还是应用兼容性问题 |

## 经验教训

### 1. “文本输入”不是单一能力，必须按语义分层建模

不同应用接受输入的方式差异极大：  
- 有些接受 AX 值写入  
- 有些接受 Unicode 事件  
- 有些只接受真实按键事件  
- 有些甚至要求窗口具有特定的 key/focus 状态  

把这些场景统一抽象成一个“type_text”黑盒，在接口层不暴露输入策略，会导致兼容性问题只能通过不断打补丁解决。

**行动项**: 为所有输入相关能力建立明确的策略层：`ax`, `unicode`, `physical`, `paste`, `auto`，并记录每种策略的适用条件与副作用。

### 2. 焦点保护机制不能脱离动作语义独立设计

“不要抢焦点”是正确目标，但不是绝对约束。某些动作天然需要短暂 key window 或激活许可。如果统一从平台层面强行禁止，会让上层功能在特殊应用中持续失效。

**行动项**: 将焦点控制从全局开关改为“按动作类型声明需求”的模型，例如：`requiresFrontmost`、`requiresKeyWindow`、`backgroundSafe`。

### 3. 兼容性问题不能只靠 app 特判，必须补齐底层通用能力

第一次修复通过 `com.apple.ScreenContinuity` 特判走剪贴板路径，虽然能快速缩小影响，但根因仍然存在：系统缺少“真实物理按键输入”能力。真正长期可维护的方案是补齐基础设施，而不是持续新增 bundle-specific workaround。

**行动项**: 对所有现有输入动作建立“能力矩阵”，优先补基础能力，再决定是否保留少量应用特判。

### 4. 工具协议、CLI、playbook 必须与底层能力同步演进

如果底层实现和上层工具描述不一致，AI agent 会继续按照旧假设调用接口，从而重复踩坑。此次修复中，CLI、MCP schema、playbook 的同步更新是必要步骤，而不是文档附属工作。

**行动项**: 把“协议层更新 + playbook 更新 + 端到端验证”纳入输入相关改动的合并检查清单。

## 预防措施

### 短期
- [ ] 为 `computer-use/type_text` 添加 iPhone Mirroring 的集成测试，覆盖 `auto / physical / unicode / ax` 四种模式
- [ ] 在文本输入结果中记录实际采用的 `method`，并在日志中输出 target bundle、pid、ref、focus 状态，便于故障排查
- [ ] 对所有使用 `type_text` 的 playbook 进行审查，明确哪些应用应优先使用 `ref + ax`，哪些应优先使用 `physical`
- [ ] 为剪贴板、前台激活、key window 相关路径增加回归测试，防止后续焦点保护改动再次破坏输入能力

### 长期
- [ ] 建立统一的“输入能力决策引擎”，基于应用类型、控件类型、历史成功率和可见状态自动选择最优输入策略
- [ ] 为 `computer-use` 建立应用兼容性矩阵，分类管理“本地控件型”“远程桥接型”“WebView 型”“游戏/虚拟化型”应用
- [ ] 引入端到端录制与回放测试，在真实 macOS 图形环境中验证输入、焦点、窗口状态和用户感知副作用
- [ ] 将焦点管理、事件派发、AX 操作三层解耦，形成可组合、可声明副作用的输入架构

## 相关文档

- `bin/alma` - CLI 入口，新增 `type_text` 的 `bundle/ref/input_method` 参数支持
- `computer-use/src/Daemon.swift` - `type_text` 主调度逻辑，输入方式选择与参数校验
- `computer-use/src/EventDispatch.swift` - 文本输入实现、物理按键派发、Unicode 输入、焦点保护协作
- `computer-use/src/FocusStealth.swift` - 防抢焦点机制，增加临时允许激活能力
- `computer-use/src/MCPServer.swift` - MCP 工具描述与 `type_text` schema 更新
- `electron/mcp-servers/computer-use.ts` - Electron 侧 MCP server，暴露新的文本输入语义
- `electron/server.ts` - 上层服务端接线与 `computer-use` 调用链相关改动
- `electron/skills/bundled/computer-use/playbooks/IPhoneMirroring.md` - iPhone Mirroring 专用 playbook
- `electron/tools/computerUseManager.ts` - Electron 工具管理层，对 `computer-use` 文本输入能力的封装与调用调整