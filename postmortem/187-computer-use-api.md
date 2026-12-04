# Postmortem: 计算机使用功能实现

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-187 |
| **严重级别** | P2 - 重要 (功能缺失／兼容性问题) |
| **影响范围** | 所有基于 Codex 模型或依赖计算机使用 API 的代理用户 |
| **发生时间** | 2026-08-06 16:44 ~ 2026-08-06 16:57 |
| **持续时间** | 约 13 分钟（以两个修复提交间隔计算；实际功能缺失时长可能更久） |
| **修复 Commits** | 2 个 |

## 事故描述

在计算机使用（Computer Use）功能的早期版本中，Alma 暴露的 API 表面与 Codex 模型所预期的契约存在显著差异，同时缺少 `select_text` 这一核心文本编辑动词。具体表现为：

1. **API 契约不匹配**：计算机使用工具未提供与 Codex 完全一致的工具命名、参数体系及语义（如使用 `app` 标识符而非 `bundle`/`pid`，通过 `element_index` 定位元素而非 `ref`，以 X keysym 和弦表示按键，坐标空间为应用窗口截图坐标系等）。使得针对 Codex Computer Use 编写的模型指令无法直接在 Alma 上执行，导致代理行为异常或调用失败。
2. **`select_text` 动词缺失**：原生 Alma 工具和 Codex 兼容层面均缺少 `select_text` 操作。代理只能使用 `set_value` 替换整个可编辑字段的全部内容，或通过键盘和弦模拟选择。这种方式不仅无法精细操控光标，还会破坏用户已输入的其他文本，造成数据丢失和使用体验急剧下降。
3. **富文本兼容缺陷**：在实现 `select_text` 时发现原有的文本读取逻辑仅处理纯字符串（`String`），对于 TextEdit 的 RTF 模式、Mail、Notes 等返回 `NSAttributedString` 的应用，`AXValue` 读取会静默失败，导致 `select_text` 无法在这些常用场景中工作。
4. **焦点窃取风险**：即使在添加 `select_text` 的初版实现中，也遗漏了焦点保护机制。某些 Cocoa 应用在自身元素获得焦点时会激活整个窗口，可能打断用户正在前台进行的其他工作。

简而言之，这是一起由于 API 兼容层不完整及功能缺失造成的影响面较广的可用性问题，限制了依赖计算机使用模型的代理在实际任务中的表现。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-06 16:44 | 添加 `select_text` 动词实现，填补 Codex 兼容 API 的最后一个空白，并带焦点保护与富文本处理 | `e76e83a1` |
| 2026-08-06 16:57 | 完整暴露 Codex 兼容的 9 个 `sky_` 动词及其转换层（`sky-compat`），使模型与 Alma 实现无缝对接 | `c4d1bb83` |

## 根因分析

### 问题 1：API 表面不兼容——模型指令无法直接运行

**文件**: `electron/mcp-servers/computer-use.ts`, `electron/mcp-servers/sky-compat.ts`

**问题**：计算机使用功能最初仅暴露了 Alma 原生设计的工具（如 `get_app_state`、`click` 等），其参数命名、元素引用方式、坐标空间等均与 Codex 模型训练时使用的合约不符。例如，Codex 模型期望使用 `app` 参数（Bundle ID 或应用名）定位目标，而 Alma 原生接口使用了 `bundle` / `pid`。模型传递 `app` 会导致调用失败；同理，模型使用 `element_index`（从最新 `get_app_state` 文本中获取的编号）定位元素，Alma 原生接口则要求 `ref`。这种差异意味着任何经 Codex 训练的代理都无法零改动地使用 Alma 的计算机使用功能。

**修复**：新增 `sky-compat.ts` 转换层与整套 `sky_` 系列工具，完整复刻 Codex 的 API 表面。关键点包括：

- 使用 `app` 作为通用应用标识符（Bundle ID ❘ displayName ❘ process name），`list_apps` 返回的 `id` 即为其可直接回传。
- 建立 `skyIndexMap` 维护各应用最近一次 `get_app_state` 时元素编号与实际 `ref` 的映射关系，支持 `element_index` 调用。
- 坐标空间统一为应用窗口截图坐标系，直接复用 Alma 已有的 `screenshot` 空间。
- 键盘操作接受 `+` 分隔的 X keysym 和弦（如 `Control_L+a`），并转换至 Alma 的和弦语法。
- 鼠标按钮及滚动方向接受 Codex 的短格式（`l/r/m`, `u/d/l/r`），通过 `normalizeMouseButton` / `normalizeDirection` 规范化。

```typescript
// 修复后的关键片段 (computer-use.ts)
// 元素索引映射
const skyIndexMap = new Map<string, string[]>();

function skyRefFor(app: string, index: number): string {
    const refs = skyIndexMap.get(app);
    if (!refs || index < 0 || index >= refs.length) {
        throw new Error(`element_index ${index} is not valid for "${app}" — call sky_get_app_state first`);
    }
    return refs[index];
}

// 示例：sky_click 同时支持 element_index 和坐标
server.registerTool('sky_click', {
    description: 'Codex-compatible: click an indexed element or coordinate...',
    inputSchema: {
        app: z.string(),
        element_index: z.number().int().optional(),
        x: z.number().optional().describe('X coordinate in the app-window screenshot.'),
        y: z.number().optional().describe('Y coordinate in the app-window screenshot.'),
        mouse_button: z.enum(['left', 'right', 'middle', 'l', 'r', 'm']).optional(),
    },
}, async args => {
    const button = normalizeMouseButton(args.mouse_button);
    if (typeof args.element_index === 'number') {
        await daemon.call('click', { ref: skyRefFor(args.app, args.element_index), button });
    } else if (typeof args.x === 'number' && typeof args.y === 'number') {
        await daemon.call('click', { x: args.x, y: args.y, bundle: args.app, coord_space: 'screenshot', button });
    }
    // ...
});
```

### 问题 2：缺失 `select_text` 动词——代理无法进行非破坏性文本编辑

**文件**: `computer-use/src/AXBridge.swift`, `electron/tools/computerUseManager.ts`, `electron/mcp-servers/computer-use.ts`

**问题**：Codex 的 macOS 窗口 API 定义中有 9 个动词，Alma 此前仅实现了 8 个，独独缺失了 `select_text`。该动词允许模型选中可编辑元素内的特定文本段落，或将光标置于匹配文本的前后。在缺失该功能时，代理只能通过 `set_value` 将整个输入框的值替换为新内容，这会导致用户之前输入的全部文本被覆盖。或者通过模拟键盘选择（如 `Shift+Left`）来尝试还原，但这种方式极不可靠且慢。对于需要精细拼接或修改部分内容的文本编辑任务，该缺失成为关键阻断点。

**修复**：在 macOS 守护进程（`Daemon.swift`）、辅助功能桥接（`AXBridge.swift`）以及前后端管道中完整实现 `select_text`。具体实现包括：

1. 在 `AXBridge` 中添加 `selectText` 方法，基于 `AXSelectedTextRange` 属性设置范围。
2. 为处理富文本，同时兼容 `String` 和 `NSAttributedString` 类型的 `AXValue`。
3. 支持通过 `prefix` / `suffix` 进行歧义消除，在多个重复文本中精确定位。
4. 根据 `selection_type` 参数（`text`, `cursor_before`, `cursor_after`）调整选中范围或光标位置。
5. 仅当目标元素尚未聚焦时才设置 `AXFocused`，避免不必要的窗口激活。
6. 整个动作被包裹在 `EventDispatch.preservingUserFocus` 守卫中，确保操作不会抢夺用户当前的前台窗口。

```typescript
// 之前缺失 select_text，现在在 computer-use.ts 中注册
server.registerTool('select_text', {
    description: 'Select a run of text inside an editable element — or place the cursor immediately before/after it — without touching the rest of the field.',
    inputSchema: {
        ref: z.string().describe('Element index/ref from the latest get_app_state.'),
        text: z.string(),
        prefix: z.string().optional(),
        suffix: z.string().optional(),
        selection_type: z.enum(['text', 'cursor_before', 'cursor_after']).optional(),
    },
}, async (args) => {
    await daemon.call('select_text', {
        ref: args.ref,
        text: args.text,
        prefix: args.prefix,
        suffix: args.suffix,
        selection_type: args.selection_type ?? 'text',
    });
    // ...
});
```

### 问题 3：富文本视图的 `AXValue` 读取缺陷

**文件**: `computer-use/src/AXBridge.swift`

**问题**：在实现 `select_text` 的过程中发现，原有的 `AXValue` 属性读取只期望返回 `String` 类型。但众多 macOS 原生应用在对富文本编辑控件使用 `kAXValueAttribute` 时返回的是 `NSAttributedString`（例如 TextEdit 的 RTF 模式、Mail.app 的撰写窗口、Notes 等）。由于 Swift 中 `as? String` 转换对 `NSAttributedString` 会返回 `nil`，导致在这些应用中无法读取任何文本，`select_text` 直接报错，影响了大部分文本编辑场景。

**修复**：在 `selectText` 内接受两种 `AXValue` 形态，优先作为 `String` 转换，失败后尝试作为 `NSAttributedString` 并取其 `string` 属性。

```swift
// 修复后的兼容性处理 (AXBridge.swift)
var rawValue: CFTypeRef?
let vErr = AXUIElementCopyAttributeValue(entry.element, kAXValueAttribute, &rawValue)
let haystackOpt: String? = {
    guard vErr == .success else { return nil }
    if let s = rawValue as? String { return s }
    if let attributed = rawValue as? NSAttributedString { return attributed.string }
    return nil
}()
guard let haystack = haystackOpt else {
    throw CUError.actionUnsupported("select_text (element has no readable AXValue text)")
}
```

### 问题 4：`select_text` 操作缺少焦点保护

**文件**: `computer-use/src/Daemon.swift`, `computer-use/src/EventDispatch.swift`

**问题**：文本选择操作通常涉及对目标元素设置 `AXFocused` 然后调整 `AXSelectedTextRange`。尽管实现中已避免在已聚焦时重复设置 `AXFocused`，但底层仍可能触发某些应用的激活行为。在与 `click` 等其它操作比较时，发现这些操作都被统一放置在 `preservingUserFocus` 守卫中运行，而初版 `select_text` 并未受到同样的保护。若在某些边缘情况下焦点被意外转移，将打断用户当前的工作流。

**修复**：在 `Daemon.swift` 的 `select_text` 处理分支中，若可解析出进程 pid，则调用 `EventDispatch.preservingUserFocus(pid:)` 包裹动作；否则降级为直接执行（无法武装焦点保护但不影响纯 AX 操作）。同时，`EventDispatch` 新增 `preservingUserFocus` 公共方法，复用已有的 `withFocusPreserved` 框架并以 `.axAction` 样式施加保护，确保与其他操作一致。

```swift
// Daemon.swift 中的焦点保护调用
if let pid = selectPid {
    try EventDispatch.preservingUserFocus(pid: pid, guardedSelect)
} else {
    try guardedSelect()
}

// EventDispatch.swift 公开的保护方法
static func preservingUserFocus<T>(pid: pid_t, _ body: () throws -> T) throws -> T {
    try withFocusPreserved(activating: pid, style: .axAction, body)
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e76e83a1` | 添加 `select_text` 动词，实现文本选择与光标定位；修复富文本读取兼容性；引入焦点保护 |
| `c4d1bb83` | 暴露完整的 Codex 兼容 `sky_*` 工具集及 `sky-compat` 转换层，统一 API 契约 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 高 | 代理无法执行精确文本选择，只能替换整个字段，导致用户已有内容丢失 |
| **兼容性断裂** | 高 | 使用 Codex 模型的代理无法在 Alma 上直接工作，需重新训练或适配 |
| **可用性受损** | 中 | 在 TextEdit、Mail 等富文本应用中，部分操作因无法读取文本而完全失效 |
| **工作流干扰** | 中 | 未保护焦点可能导致窗口意外前置，打断用户的并行操作 |

## 经验教训

### 1. 面向模型契约的 API 设计必须严格对齐

当复刻一个已知的模型接口（如 Codex Computer Use）时，工具名、参数名、参数类型、坐标空间、按键语法等每一个细节都直接影响模型调用的成功率。即使功能性上可以完成任务，契约上的任何偏差都会造成“静默”的兼容失败。未来在实现此类适配层时，必须首先完整获取并分析目标模型的官方文档与源码契约，进行逐项对照检验。

**行动项**: 制定“模型契约对齐检查清单”，要求在接入任何外部模型接口前完成所有动词、参数和语义的自动化对比测试。

### 2. 辅助功能操作需充分考虑内容格式变化

macOS 辅助功能 API 中，同一属性（如 `AXValue`）可能因控件类型或内容类型返回不同的 CF 类型。依赖 `as? String` 这种单一类型转换是脆弱模式。任何从辅助功能获取文本的操作都应同时处理字符串和属性字符串，并对其进行防御性检查。

**行动项**: 对现有所有通过 `AXValue`、`AXTitle`、`AXDescription` 等获取文本的代码进行审计，确保兼容 `NSAttributedString` 类型。

### 3. 所有可能改变窗口状态的 AX 操作都应纳入焦点保护

即使是看似“轻量”的 AX 属性写入（如 `AXSelectedTextRange`），也可能触发某些应用的激活响应。实现时不应推测该操作“可能不会激活”，而应直接复用与 `click` 等相同的焦点保护机制。`preservingUserFocus` 应成为 AX 写入操作的默认模式。

**行动项**: 为所有由用户进程触发的 AX 写入操作添加 `preservingUserFocus` 包装，并提供统一的内部 API，避免各自实现。

## 预防措施

### 短期

- [ ] 对计算机使用工具进行完整的 Codex 契约符合性回归测试，包含所有 9 个动词及参数变体。
- [ ] 在 CI 中加入专门的富文本应用场景（如 TextEdit RTF）测试，确保 `select_text` 和 `get_app_state` 能在多种应用下正常工作。
- [ ] 为 `select_text` 添加焦点窃取检测监控，记录任何意外激活事件。

### 长期

- [ ] 构建“契约模拟器”测试框架，可直接加载 Codex 或其它模型的计算机使用指令回放，验证 Alma 的工具响应是否与预期一致。
- [ ] 推广辅助功能属性的多类型安全读取模式，形成内部规范，避免单一类型假设。
- [ ] 完善焦点保护机制的生命周期管理，为所有可能触发窗口交互的后台操作提供标准防护。

## 相关文档

- `electron/mcp-servers/sky-compat.ts` - Codex 兼容转换层（正规化、元素编号渲染等）
- `electron/mcp-servers/computer-use.ts` - MCP 工具注册层，包含 `sky_*` 及 `select_text`
- `computer-use/src/AXBridge.swift` - 辅助功能桥接，`selectText` 实现与富文本兼容
- `computer-use/src/Daemon.swift` - 守护进程命令路由，`select_text` 焦点保护
- `computer-use/src/EventDispatch.swift` - 焦点保护公共方法 `preservingUserFocus`
- `electron/server.ts` - HTTP API 端点注册，新增 `/api/computer-use/select_text`
- `electron/tools/computerUseManager.ts` - 管理器层，`select_text` 命令添加