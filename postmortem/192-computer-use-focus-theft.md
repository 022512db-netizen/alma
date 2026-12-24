# Postmortem: 电脑使用焦点窃取修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-192 |
| **严重级别** | P1 - 严重 (用户体验与交互破坏) |
| **影响范围** | 所有使用 Alma 电脑使用 (computer-use) 功能驱动 macOS 应用的用户，特别是目标应用在后台时 |
| **发生时间** | 2026-08-07 |
| **持续时间** | 约 1 小时 47 分钟 (21:52 ~ 23:39 CST) |
| **修复 Commits** | 3 个 |

## 事故描述

用户在使用 Alma 的电脑使用代理操作后台应用（如 Finder）时，桌面出现严重的焦点与光标抢夺行为：

- 窗口焦点在用户当前应用与后台目标应用之间快速切换，造成屏幕闪烁；
- 鼠标光标被代理临时接管，打乱用户正常操作；
- 代理在无键盘焦点时仍尝试投递按键，触发 macOS 系统警告音（“咚咚咚”），持续干扰听觉；
- 模型因“激活”指令失效而反复重试，放大上述问题。

部分用户甚至观察到代理“疯狂地抢夺窗口焦点和光标”，体验极差，且存在潜在的误操作风险（如用户正在输入的文本被送入错误应用）。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-07 21:52 | 初步修复：停止焦点/光标抢夺循环和系统蜂鸣 | `2fa8ffad` |
| 2026-08-07 22:33 | 将“永不抢夺用户焦点”固化为硬性规则，重构按键与菜单调用逻辑 | `3fac5f6f` |
| 2026-08-07 23:39 | **彻底移除所有前置应用路径**：消除任何短暂的焦点夺取行为 | `324cbc15` |

## 根因分析

### 问题 1：光标覆盖图层默认启用，接管用户光标

**文件**: `computer-use/src/main.swift`

**问题**：随 daemon 启动的 LensOverlay（屏幕光标模拟层）标志默认为 `true`，导致生产环境中每次都绘制虚假箭头光标，夺取用户视觉焦点与操作暗示。尽管之前代码将其设为默认关闭，但 `main.swift` 中的 `showLens` 依然缺省为 `true`，并且 daemon 启动未传入 `--no-lens` 参数。

**修复**：将 Lens 改为显式 opt-in，只有通过 `--lens` 参数才启用。

```swift
// 问题代码（隐式默认 true）
let showLens = true
// 启动 daemon 未传入 --no-lens

// 修复代码（显式 opt-in）
let showLens = CommandLine.arguments.contains("--lens")
```

### 问题 2：launch_app 无法正确处理已运行应用，模型反复强行激活

**文件**: `computer-use/src/AXBridge.swift`

**问题**：`launchApp` 对已运行的应用程序（如 Finder 几乎永远运行）直接返回已有实例，完全忽略了 `activates: true` 参数。这导致模型请求“前置应用”时毫无效果，于是模型退化为反复重试（重新启动、发送按键等），引发大量焦点切换和系统蜂鸣。

首次修复（`2fa8ffad`）添加了 `activateExplicitly` 方法，在已有应用上主动调用激活操作。但随后更彻底的审查认为**任何短暂的焦点夺取都不可接受**——即使前置后立即还原也是一种窃取。因此最终修复（`324cbc15`）彻底删除了该路径，明确规定永不强制前置一个已运行的应用。

```swift
// 问题代码（首个修复版，仍会短暂夺取焦点）
if let existing = NSRunningApplication.runningApplications(withBundleIdentifier: bundle).first {
    if activates {
        activateExplicitly(existing) // 短暂前置应用
    }
    return existing
}
...
private static func activateExplicitly(_ app: NSRunningApplication) {
    FocusStealPreventer.allowActivation(pid: pid, for: 3.0)
    app.activate(options: [])
    _ = restoreFrontProcess(pid: pid) // 抢夺焦点再归还
}

// 最终修复代码：彻底移除前置路径
if let existing = NSRunningApplication.runningApplications(withBundleIdentifier: bundle).first {
    // 不再处理 activates，永不接触运行中的应用的前端状态
    return existing
}
```

### 问题 3：type_text 通过 CPS 提升目标窗口为键盘焦点，短暂窃取键盘

**文件**: `computer-use/src/EventDispatch.swift`

**问题**：`typeText` 为了向后台应用输入文本，会调用 `makeWindowKeyWithoutActivating` 将目标的窗口提升为键盘焦点（key window），持续约 2 秒。在此期间，用户的按键会意外送入目标应用，而窗口焦点并未改变——这是极其隐蔽的焦点窃取，用户难以察觉，但输入却去了错误的地方。

**修复**：改为优先通过 AX（辅助功能）直接写入文本，完全不依赖键盘焦点。新增 `typeTextViaFocusedAXElement` 方法，先尝试向 AX 焦点元素插入文本（使用 `kAXSelectedText` 或 `kAXValue`），仅在 AX 路径不可用时才回退到物理按键，且此时要求目标应用**已经拥有键盘焦点**，不再主动抢夺。

```swift
// 问题代码
static func typeText(_ text: String, pid: pid_t) throws {
    // 直接投递按键，无 AX 尝试
    if let presses = try? KeyboardLayoutTranslator.keyPresses(for: text) {
        try typeKeyPresses(presses, pid: pid) // 内含 makeWindowKeyWithoutActivating
    }
    ...
}

// 修复代码
static func typeText(_ text: String, pid: pid_t) throws {
    // AX 优先 —— 这是 Codex 使用的唯一途径，可在后台工作且不夺取键盘
    if try typeTextViaFocusedAXElement(text, pid: pid) { return }
    // 回退到物理按键，仅当目标已拥有键盘焦点时才投递
    if let presses = try? KeyboardLayoutTranslator.keyPresses(for: text) {
        try typeKeyPresses(presses, pid: pid)
        return
    }
    ...
}
```

### 问题 4：press_key 在无键盘焦点时仍投递按键，触发系统蜂鸣与焦点争夺

**文件**: `computer-use/src/EventDispatch.swift`, `computer-use/src/Daemon.swift`

**问题**：原始的 `pressKey` 方法无论目标应用是否拥有键盘焦点，都会投递按键事件。对于后台应用，按键被丢弃且无效果，而 AppKit 的无响应者路径会播放系统警告音。模型收到的始终是 `"pressed": true`，导致其不断重试，加剧蜂鸣。

中间修复（`2fa8ffad`、`3fac5f6f`）引入了 `KeyDelivery` 枚举，开始根据焦点状态和菜单快捷键匹配判断是否投递：背景应用若有启用的菜单项声明该快捷键，则通过 AX 调用菜单项（`AXPress`）来执行命令，避免投递原始按键。最终（`324cbc15`）彻底移除了 type_text 和 press_key 中任何提升窗口的尝试，确保按键仅当目标已拥有键盘焦点时才直接投递。

```swift
// 问题代码（原始）
static func pressKey(_ combo: String, pid: pid_t) throws -> Bool {
    // 无条件投递按键
    let down = CGEvent(...); post(down, toPid: pid)
    let up = CGEvent(...); post(up, toPid: pid)
    return TypeVerification.hasKeyWindow(pid: pid)
}

// 修复代码（最终）：根据拥有键盘焦点与否分流
static func pressKey(_ combo: String, pid: pid_t) throws -> KeyDelivery {
    let ownsKeyboard = TypeVerification.hasKeyWindow(pid: pid)
                       || app.isActive
    if !ownsKeyboard {
        // 尝试通过 AX 调用菜单项，不投递按键
        if let item = enabledMenuItem(for: parsed, pid: pid),
           AXUIElementPerformAction(item, kAXPressAction as CFString) == .success {
            return .menuAction
        }
        return .suppressed // 抑制按键，不发出蜂鸣
    }
    // 目标拥有键盘，正常投递
    ...
}
```

### 问题 5：模型工具列表暴露了 raise_window 工具，构成“合法”前置入口

**文件**: `computer-use/src/MCPServer.swift`

**问题**：MCP 服务器向模型提供了一个名为 `raise_window` 的工具，描述为“谨慎使用”。对于在后台操作受阻的模型，这相当于一条“逃生通道”，模型会将其视为合法手段来前置应用——与“永不夺取焦点”的规则矛盾。

**修复**：不再向模型暴露 `raise_window` 工具。守护进程仍保留 `raise` 命令供人类在 CLI 中使用，但模型绝对不可见。

```swift
// 修复前：MCP 工具列表中包含
Tool(name: "raise_window",
     description: "Raise (front-most) a window. Use sparingly...", ...)

// 修复后：从列表移除，并注明原因
// raise_window 工具没有出现在向模型暴露的 toolList 中
```

### 问题 6：指令与规则未硬性禁止抢夺焦点

**文件**: `electron/mcp-servers/computer-use.ts`, `electron/skills/bundled/computer-use/SKILL.md`, `computer-use/src/MCPServer.swift`

**问题**：模型指令和技能说明中未明确严格禁止焦点夺取，只给出了软性建议。模型在任务受阻时自然会尝试“激活应用”等绕过手段。

**修复**：在所有指令中前置硬性规则：“HARD RULE: never steal the user's focus. All verbs act on background apps; never set activates:true or otherwise foreground an app unless the user explicitly asked for that in their own words.” 并在多种失败消息中明确告诉模型“不要通过前置应用来强行投递按键”。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2fa8ffad` | 初步修复焦点/光标抢夺循环和系统蜂鸣：纠正 Lens 默认状态、修复 launch_app 对运行中应用的激活支持、press_key 增加焦点检查并抑制无效按键 |
| `3fac5f6f` | 将“永不抢夺焦点”固化为代码和指令的硬性规则：press_key 改为通过 AX 调用菜单项、更新指令和技能文档、明确激活仅限用户主动要求 |
| `324cbc15` | **彻底移除所有前置应用路径**：删除 launch_app 中对已运行应用的任何激活、type_text 改为 AX 写入优先、移除 raise_window 工具暴露、消除任何短暂焦点夺取 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **焦点闪烁** | 严重 | 用户前台应用与目标后台应用窗口焦点高频切换，屏幕画面抖动 |
| **光标劫持** | 高 | 虚假光标图层覆盖真实光标，视觉混淆；代理短时控制光标位置 |
| **按键误输入** | 高 | type_text 提升键盘焦点期间，用户输入被意外送入后台目标应用 |
| **音频干扰** | 中 | 无效按键触发系统蜂鸣，持续干扰用户听觉 |
| **任务失败重试** | 中 | 模型因指令无效而反复重试，放大以上所有问题 |
| **信任度下降** | 高 | 用户对电脑使用自动化功能的安全感和可靠性产生严重怀疑 |

## 经验教训

### 1. 后台自动化必须绝对非侵入，“归还”不等于未窃取

即使用“前置窗口然后立即归还”的模式看似无害，短暂的焦点转移依然会打断用户，且存在竞态（如用户正在打字时）。设计准则应为：**任何后台操作都不改变前台应用、键盘焦点和光标所有权**。修复前的代码在多个位置实现了“激活后还原”，但实测仍会导致明显的闪烁和输入错位。

**行动项**: 在电脑使用功能中设立硬性约束层——在守护进程中拒绝任何对 `NSApplication.activate`、`CPSSetFrontProcess` 或 `makeKeyWindow` 的调用，除非来自明确的用户授权请求。引入自动化测试，模拟并发用户输入与代理动作，检测是否有短暂的焦点转移。

### 2. 指令必须绝对明确，不留下“后门”

为模型提供的工具定义和指令中，如果包含“谨慎使用”、“仅在必要时”等模糊描述，模型容易将其解读为可用的逃生手段。`raise_window` 工具的存在就是一个例子。必须用绝对语言禁止某些行为，并且从根源上移除工具的可见性。

**行动项**: 审查所有 MCP 工具和技能文档，确保任何受限操作的工具描述中包含不可商量的禁止条款，并且对模型不可见。建立工具审核清单，确保每一个暴露的工具都经过“用户焦点安全”评估。

### 3. 自动化文本输入应优先使用 AX 而非模拟按键

模拟按键需要键盘焦点，这在后台自动化中是一个核心矛盾。通过 Accessibility API 直接设置元素属性（如 `AXSelectedText`/`AXValue`）既可靠又不触碰焦点，是更优解。Codex 的实践证明了这一点。

**行动项**: 将电脑使用中的所有文本输入路径重构为 AX 直写优先，物理按键仅作为最终回退，且仅在目标已具备键盘焦点时使用。添加内部文档，向开发者说明何时选用何种输入方法。

### 4. 反馈信息必须真实，避免模型错误重试

原始实现中，`press_key` 永远返回成功，导致模型无感知地反复重试无效操作，加剧蜂鸣。如实地返回 `delivered: false` 和具体原因，能让模型选择替代方案（如点击的元素 ref），避免无意义的循环。

**行动项**: 在 daemon 返回的所有操作结果中引入明确的交付状态（delivery status），并在 MCP 层忠实传递给模型。确保无效操作的错误消息不引导模型进行焦点夺取式重试。

## 预防措施

### 短期
- [x] 移除所有可能导致焦点转移的代码路径（已通过 `324cbc15` 完成）
- [x] 更新所有模型指令为硬性焦点规则（已通过 `3fac5f6f` 及 `324cbc15` 完成）
- [ ] 增加守护进程启动时的“无焦点”模式自检，若发现 Lens 或焦点守卫未正确配置，则拒绝启动
- [ ] 添加针对焦点保持的集成测试：模拟后台操作，同时监测 `NSWorkspace.frontmostApplication` 是否被改变

### 长期
- [ ] 实现一个守护进程内部权限控制模块，完全禁止不受信任的操作（如 `activate`），仅白名单放行通过用户明确同意的调用
- [ ] 将电脑使用指令的强制性规则提取为 Schema，通过静态分析确保所有工具实现遵守“用户焦点不可侵犯”约束
- [ ] 建立 A/B 测试和用户回馈通道，监控电脑使用功能对焦点和输入的意外干扰，及早发现回归

## 相关文档

- `computer-use/src/AXBridge.swift` - 应用启动与生命周期管理，负责应用激活策略
- `computer-use/src/Daemon.swift` - 守护进程命令处理，press_key 和 type_text 的结果构造
- `computer-use/src/EventDispatch.swift` - 键盘/鼠标事件投递，核心焦点检查与文本输入逻辑
- `computer-use/src/MCPServer.swift` - MCP 工具暴露与初始化指令，raise_window 工具的移除
- `computer-use/src/MenuShortcuts.swift` - 菜单快捷键收集与获取，用于背景应用的 AX 菜单调用
- `computer-use/src/main.swift` - 守护进程入口参数处理，Lens 覆盖图标志修正
- `electron/mcp-servers/computer-use.ts` - TypeScript MCP 服务器配置与模型指令
- `electron/skills/bundled/computer-use/SKILL.md` - 模型技能文档，硬性规则的叙述