# Postmortem: 修复 iOS Agent 徽标与菜单图标显示问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-299 |
| **严重级别** | P3 - 一般（UI / 品牌视觉问题） |
| **影响范围** | 所有使用 iOS 原生 Alma 中 Agent 列表、新建标签菜单、新建工作区 Picker 的用户；涉及 Claude、Codex、Pi 三个 Agent 徽标 |
| **发生时间** | 2026-10-31 ~ 2026-11-01 |
| **持续时间** | 约 9 分钟（首个修复提交到最后一个修复提交的时间差） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 原生 Alma 的 Agent 视觉标识存在两类明显问题：

1. **菜单/选择器中的 Agent 图标显示为“蓝色大块”**  
   在“New Tab”菜单和“New Workspace”的 Picker 中，Claude、Codex、Pi 三个 Agent 的图标被系统按模板图片（template image）渲染，整个图标被填充为统一的蓝色色块，而不是保留各自品牌的颜色。这导致用户在选择 Agent 时无法通过图标快速区分，视觉辨识度严重下降。

2. **Codex 和 Pi 的正式徽标并非官方 Logo**  
   `AgentCodex` 与 `AgentPi` 资源中使用的 SVG 是手绘/近似图形，并非官方品牌 Logo。Codex 显示为通用几何星形图形，Pi 显示为类似希腊字母 π 的手绘样式，而不是官方 Pi 方块结构 Logo。

该问题属于 UI 与品牌展示缺陷，不涉及数据泄漏、崩溃或安全问题，但会影响用户对 Agent 身份的识别以及对产品专业度的感知。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-31 23:53:23 +0800 | 修复 Codex 和 Pi 徽标为真实官方 Logo，替换手绘 SVG | `95d2d279` |
| 2026-11-01 00:02:33 +0800 | 新增菜单专用 `*Menu` 图像资源，并以 original 渲染模式替换菜单/Picker 中的图标使用 | `65ab6153` |

## 根因分析

### 问题 1：AgentKind 缺少菜单专用图像抽象

**文件**: `ios-native/Alma/Agents/AgentModels.swift`

**问题**：`AgentKind` 之前只暴露了通用的 `image` 属性，菜单和 Picker 直接复用了主头像/主徽标资源。菜单渲染上下文与主头像渲染上下文不同：在 SwiftUI 的 `Menu`、`Label` 和 `Picker` 中，系统可能会将图像按 template intent 渲染，统一应用 tint 颜色，从而覆盖 Agent 自身颜色。

```swift
// 修复前，AgentKind 仅拥有 image，菜单/Picker 直接复用它
        case .pi: "AgentPi"
        }
    }

// 修复后，新增菜单专用 image 计算属性
    /// The agent's mark in its own colours, padded to an SF Symbol's size,
    /// for menus and pickers: there a template image takes the accent tint
    /// and fills the whole slot.
    var menuImage: String { image + "Menu" }
```

**修复**：引入 `menuImage` 计算属性，明确区分“普通图像资源”与“菜单/选择器图像资源”。这样 UI 调用方不再直接用 `image`，而是用 `menuImage`。

---

### 问题 2：AgentsHomeView 在菜单和 Picker 中直接使用 `agent.image`

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`

**问题**：所有菜单与选择器入口都使用了同一个 `agent.image`。当这些位置将图片作为模板图像渲染时，Agent 自身的多色 Logo 被系统 tint 成蓝色大块，导致用户无法区分 Claude、Codex 和 Pi。

```swift
// 修复前：菜单和 Picker 均直接使用 agent.image
Button { start(agent, in: ws, snapshot: snapshot) } label: { Label(agent.title, image: agent.image) }
...
Label(agent.title, image: agent.image)
...
ForEach(AgentKind.allCases) { Label($0.title, image: $0.image).tag(Optional($0)) }

// 修复后：统一改为 agent.menuImage
Button { start(agent, in: ws, snapshot: snapshot) } label: { Label(agent.title, image: agent.menuImage) }
...
Label(agent.title, image: agent.menuImage)
...
ForEach(AgentKind.allCases) { Label($0.title, image: $0.menuImage).tag(Optional($0)) }
```

**修复**：三处菜单/选择器调用全部切换到 `agent.menuImage`，将 UI 入口与专用资源绑定。

---

### 问题 3：菜单图标资源缺少 original 渲染声明

**文件**:  
- `ios-native/Alma/Resources/Assets.xcassets/AgentClaudeMenu.imageset/Contents.json`
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodexMenu.imageset/Contents.json`
- `ios-native/Alma/Resources/Assets.xcassets/AgentPiMenu.imageset/Contents.json`

**问题**：原先不存在 `*Menu` 资源。即使新增了 SVG，如果没有声明 `template-rendering-intent: original`，Asset Catalog 仍可能在菜单中将其作为模板图渲染，统一染成 accent 色。

```json
// 新增的 AgentCodexMenu/Contents.json 关键片段
{
  "images": [
    {
      "filename": "codex.svg",
      "idiom": "universal"
    },
    {
      "filename": "codex-dark.svg",
      "idiom": "universal",
      "appearances": [
        {
          "appearance": "luminosity",
          "value": "dark"
        }
      ]
    }
  ],
  "properties": {
    "preserves-vector-representation": true,
    "template-rendering-intent": "original"
  }
}
```

**修复**：新增专用 `*Menu` imageset，并通过 `template-rendering-intent: original` 确保 Agent Logo 使用自身颜色渲染，而不是被系统 tint 填充。Codex 还额外提供 `codex-dark.svg`，用于 dark mode。

---

### 问题 4：Codex 与 Pi 主徽标仍为手绘图而非官方 Logo

**文件**:  
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodex.imageset/codex.svg`
- `ios-native/Alma/Resources/Assets.xcassets/AgentPi.imageset/pi.svg`

**问题**：Codex 与 Pi 的主徽标 SVG 路径是早期手绘近似图形，不是官方 Logo。Codex 旧资源为通用几何图形，Pi 旧资源为希腊字母 π 风格路径。用户在 Agent 列表中看到的并不是对应产品的真实品牌标识。

```svg
// Codex 旧资源：手绘几何标志
<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="#000" fill-rule="evenodd" d="M21.55 10.004a5.416..."/></svg>

// Codex 新资源：官方 Codex Logo 路径
<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="#000" fill-rule="evenodd" clip-rule="evenodd" d="M8.086.457a6.105..."/></svg>
```

```svg
// Pi 旧资源：π 字母风格手绘图
<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="#000" d="M4.6 4.5h15.2a1.3..."/></svg>

// Pi 新资源：官方 Pi 方块结构 Logo
<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 560 560"><path fill="#000" d="M420 280H280V140H0V0H420V280Z"/><path fill="#000" d="M560 560H420V280H560V560Z"/><path fill="#000" d="M140 560H0V140H140V280H280V420H140V560Z"/></svg>
```

**修复**：替换为官方 Logo 的矢量路径，使 Agent 主徽标恢复真实品牌标识。

## 复现步骤

1. 打开 iOS 原生 Alma 应用，进入 Agents 首页。
2. 点击“New Tab”菜单，或打开“New Workspace”Sheet 的 Picker。
3. 观察菜单中 Claude、Codex、Pi 的图标：
   - 修复前：三个图标均显示为蓝色大块，无法区分各自的品牌颜色。
4. 返回主列表，观察 Codex 和 Pi 徽标：
   - 修复前：Codex 和 Pi 显示为手绘近似图形，不是官方 Logo。
5. 在 light / dark 模式下分别查看 Codex 菜单图标，确认深色模式下有独立资产。

## 修复方案

### 1. 分离菜单与主图像资源

通过 `menuImage` 计算属性将菜单/选择器场景与普通 Agent 图像资源解耦：

```swift
var menuImage: String { image + "Menu" }
```

### 2. 新增 original 渲染菜单资产

为 Claude、Codex、Pi 分别新增 `*Menu.imageset`，声明：

```json
"template-rendering-intent": "original"
```

确保在菜单和 Picker 中保留 Agent 自身颜色。

### 3. 替换为官方 Logo 矢量路径

用官方 Codex 和 Pi 矢量路径替换早期手绘 SVG，从源头修正品牌标识。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `95d2d279` | fix(ios): Codex and pi marks are their real logos, not drawings of them |
| `65ab6153` | fix(ios): agent menus show each logo in its own colours at symbol size, not a big blue blob |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉混淆** | 中 | 菜单/选择器中的 Agent 图标全部被 tint 成蓝色大块，用户难以区分 Agent |
| **品牌误导** | 中 | Codex 和 Pi 显示错误的手绘 Logo，而非官方品牌标识 |
| **深色模式兼容性** | 低 | Codex 菜单原先没有 dark mode 独立资产，明暗模式下视觉效果可能不佳 |
| **用户体验** | 低 | 新用户可能无法通过图标快速建立 Agent 与品牌的对应关系 |

## 经验教训

### 1. 不同渲染上下文不能复用同一图像资产

同一张图片在“列表头像”和“菜单/Picker”中可能被系统以不同 intent 渲染。菜单、导航条、工具栏等位置更常使用 template rendering，会使用 accent tint 填充整个图像。

**行动项**: 为需要保留原始颜色的 UI 场景建立专用 image set，并显式声明 `template-rendering-intent: original`。

### 2. 品牌资产必须使用官方矢量资源

手绘或近似路径虽然可以临时占位，但会长期误导用户并降低产品专业度。品牌 Logo 应直接使用官方 SVG，且需要经过视觉评审。

**行动项**: 对现有 Agent 资产进行品牌审计，替换所有非官方 Logo 路径，并建立新增 Agent 时的品牌资产校验流程。

### 3. 原始颜色图标必须考虑深色模式

当菜单图标使用 original 渲染并保留自身颜色时，某些深色 Logo 在 dark mode 下可能不可见或对比度不足。应为这些资源提供 dark appearance variant。

**行动项**: 为所有 original 渲染的菜单图标补充 dark 模式变体，并在 light/dark 两种模式下进行人工或截图验证。

## 预防措施

### 短期

- [ ] 审计所有 `Agent*` imageset，确认主徽标均为官方 Logo，菜单资源均使用 original 渲染。
- [ ] 为每个新增 Agent 建立 `AgentX` 与 `AgentXMenu` 两套资源，并补充 dark mode variant。
- [ ] 在 Agent 菜单和 Picker 的 UI 验收清单中增加 light/dark 模式下的图标颜色检查。

### 长期

- [ ] 引入 Asset Catalog 校验脚本，自动检查 SVG 的 viewBox、`template-rendering-intent`、dark appearance variant。
- [ ] 封装统一的 AgentIcon 组件，在菜单/选择器场景强制使用 `menuImage`，避免直接使用 `image`。
- [ ] 添加 UI snapshot 测试，覆盖 Agent 列表、菜单和 Picker 在 light/dark 模式下的渲染结果。

## 相关文档

- `ios-native/Alma/Agents/AgentModels.swift` - 新增 `menuImage` 计算属性，区分菜单图标资源
- `ios-native/Alma/Agents/AgentsHomeView.swift` - 菜单和 Picker 切换到 `agent.menuImage`
- `ios-native/Alma/Resources/Assets.xcassets/AgentClaudeMenu.imageset/Contents.json` - Claude 菜单图标资源元数据
- `ios-native/Alma/Resources/Assets.xcassets/AgentClaudeMenu.imageset/claude.svg` - Claude 菜单图标 SVG
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodexMenu.imageset/Contents.json` - Codex 菜单图标资源元数据（含 dark variant）
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodexMenu.imageset/codex.svg` - Codex 菜单图标 SVG
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodexMenu.imageset/codex-dark.svg` - Codex dark mode 菜单图标 SVG
- `ios-native/Alma/Resources/Assets.xcassets/AgentPiMenu.imageset/Contents.json` - Pi 菜单图标资源元数据
- `ios-native/Alma/Resources/Assets.xcassets/AgentPiMenu.imageset/pi.svg` - Pi 菜单图标 SVG
- `ios-native/Alma/Resources/Assets.xcassets/AgentCodex.imageset/codex.svg` - 修复后的 Codex 主徽标 SVG
- `ios-native/Alma/Resources/Assets.xcassets/AgentPi.imageset/pi.svg` - 修复后的 Pi 主徽标 SVG