# Postmortem: 桌面端界面布局与渲染修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-347 |
| **严重级别** | P2 - 中等 (界面渲染与布局缺陷) |
| **影响范围** | 所有使用桌面端原生界面的用户，尤其是窗口宽度较窄、消息中包含图片、打开了 Dock 的场景 |
| **发生时间** | 2026-11-08 10:27:07 ~ 2026-11-08 10:27:13 |
| **持续时间** | 约 6 秒（三个修复提交在 6 秒内完成；缺陷本身在此之前已存在于相关功能中） |
| **修复 Commits** | 3 个 |

## 事故描述

桌面端原生界面中存在三处相互独立的布局与渲染缺陷，均与弹性容器缺少收缩约束有关。具体表现为：

1. **消息图片被裁剪而非缩放**：用户消息、工具结果、推理输出中嵌入的图片，其外层包裹容器没有设置最大宽度约束。图片自身的 `MaxWidthPercent(100)` 相对于被图片固有宽度撑开的容器解析，导致图片无法缩小，最终被外层列裁剪，用户无法查看完整图片。

2. **编写器模型标签被剪裁而非省略号截断**：在窄窗口下，编写器工具栏没有正确收缩。左侧工具和模型芯片之间没有合理的弹性收缩能力，导致模型名称标签在工具栏边缘被直接剪裁，而不是以省略号截断。在极窄工具栏下，标签和 chevron 也没有按预期隐藏，只保留模型 Logo。

3. **窄窗口下 Dock 被推出屏幕**：主聊天列保持了内容的最小固有宽度（例如编写器工具栏、宽图片），没有设置收缩约束。当窗口宽度较窄且侧边栏和 Dock 同时打开时，聊天列无法收缩让出空间，Dock 被推到窗口右边缘之外，用户无法访问。

这些问题属于界面层面的布局缺陷，不涉及数据丢失或安全问题，但会显著影响用户体验，尤其在小窗口、多面板、富媒体消息等场景下。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-08 10:27:07 | 修复窄窗口下主聊天列无法收缩、Dock 被推出屏幕的问题 | `b1591f59` |
| 2026-11-08 10:27:11 | 修复编写器模型标签被剪裁而非省略号截断的问题 | `568e6933` |
| 2026-11-08 10:27:13 | 修复消息图片被裁剪而非按列宽缩放的问题 | `3a638734` |

## 根因分析

### 核心问题：弹性布局容器缺少收缩与溢出裁剪约束

桌面端原生界面使用 Go 语言实现 UI，其布局系统模拟了 Electron 版本中基于 Tailwind CSS 的 Flexbox 行为。在 CSS Flexbox 中，弹性子项默认的 `min-width` 为 `auto`，这会导致子项不会收缩到低于其内容的最小固有宽度（`min-content`），除非显式设置 `min-width: 0`。同样，`overflow: hidden` 用于裁剪溢出内容。

在本次事故的三个问题中，多个核心布局容器都缺少对应的 `MinWidth(0)` 和 `Clip()` 约束，导致：

- 弹性子项无法在空间不足时收缩；
- 子项内容的最小固有宽度撑大了父容器；
- 溢出内容被错误裁剪或推动兄弟面板超出可视区域。

### 问题 1: 图片外层容器未限制最大宽度，导致图片无法缩放

**文件**: `desktop-native/internal/app/messages_media.go`, `desktop-native/internal/app/messages_tool_ptc.go`, `desktop-native/internal/app/mz_tools.go`, `desktop-native/internal/app/w5_reasoning.go`

**问题**：用户消息、工具结果、推理输出中的图片外层使用 `AlignSelf(ui.Start)` 模拟 `inline-block`，以便悬停按钮可以定位在图片上。但该容器没有设置 `MaxWidthPercent(100)`。当图片设置 `MaxWidthPercent(100)` 时，其百分比是相对于父容器宽度解析的；由于父容器宽度被图片固有宽度撑开，`100%` 等于图片自身宽度，图片无法缩小，最终被更外层的列裁剪。

**修复**：为所有图片外层容器增加 `.MaxWidthPercent(100)`，使容器最大宽度限定为父列宽度，图片的百分比宽度据此正确缩放。

**messages_media.go 修复前：**
```go
box := ui.Box(key).Margin(6.5, 0).AlignSelf(ui.Start) // w5: inline-block, so the button sits on the image
```

**修复后：**
```go
box := ui.Box(key).Margin(6.5, 0).AlignSelf(ui.Start).MaxWidthPercent(100) // w5: inline-block, so the button sits on the image
```

**mz_tools.go 修复前：**
```go
ui.Column(c).Gap(6.5).AlignItems(ui.Start).Children(func() {
    for _, im := range imgs {
        ui.Column(c.Key("mzimg:" + im.key)).AlignItems(ui.Start).Children(func() {
            a.msgImage(c, p, ts, im.u, "", wh*.6, 8.125, true)
        })
    }
})
```

**修复后：**
```go
ui.Column(c).Gap(6.5).AlignItems(ui.Start).MaxWidthPercent(100).Children(func() {
    for _, im := range imgs {
        ui.Column(c.Key("mzimg:" + im.key)).AlignItems(ui.Start).MaxWidthPercent(100).Children(func() {
            a.msgImage(c, p, ts, im.u, "", wh*.6, 8.125, true)
        })
    }
})
```

### 问题 2: 编写器工具栏未正确收缩，模型标签被剪裁而非省略号截断

**文件**: `desktop-native/internal/app/composer.go`

**问题**：Electron 版本的 `PromptInputTools` 具有 `min-w-0 overflow-hidden`，因此在窄窗口下左侧工具会让出空间，右侧按钮保持可见，模型标签以省略号截断。但在桌面端原生实现中，工具栏 Row 没有 `MinWidth(0).Clip()`，导致工具区和模型芯片都不会收缩；窗口变窄时，标签被工具栏边缘直接裁剪，没有出现省略号。此外，模型芯片按钮自身也没有收缩能力，`cmpModelChip` 中的文本标签缺少 `MinWidth(0)`，无法正确截断。

**修复**：将工具栏拆分为嵌套 Row，外层保持整体布局，内层 `cmp-tools` Row 设置 `MinWidth(0).Clip()`，使工具区可收缩。模型芯片按钮增加 `.MinWidth(0).Shrink(1)`，标签文本增加 `.MinWidth(0)`。同时根据工具栏宽度计算 `showLabel`，当宽度低于 `cmpToolbarLabelMin`（36 * 13 = 468px）时只显示 Logo，隐藏标签和 chevron。

**composer.go 修复前（工具栏结构）：**
```go
ui.Row(c).Height(29.3).Margin(3.225, 0, 3.225, 0).Padding(0, 4.9, 0, a.cgToolbarPadL(3.3)).Gap(3.2).AlignItems(ui.Center).Children(func() {
    qc := a.qwQuickChat()
    if !qc {
        a.cmpGoalAction(c, p, key, cur, busy)
    }
    // ... 其余工具项 ...
    a.cmpModelChip(c, p, key, cur)
    if !home && !qc {
        a.contextGauge(c, p)
        a.qwPlStatusBar(c, p)
    }
    ui.Spacer(c)
    // ...
})
```

**修复后：**
```go
bar := ui.Row(c.Key("cmp-toolbar")).Height(29.3).Margin(3.225, 0, 3.225, 0).Padding(0, 4.9, 0, a.cgToolbarPadL(3.3)).Gap(3.2).AlignItems(ui.Center)
barW := bar.Bounds().W
showLabel := barW == 0 || barW >= cmpToolbarLabelMin
bar.Children(func() {
    ui.Row(c.Key("cmp-tools")).MinWidth(0).Clip().Gap(3.2).AlignItems(ui.Center).Children(func() {
        if !qc {
            a.cmpGoalAction(c, p, key, cur, busy)
        }
        // ... 其余工具项 ...
        a.cmpModelChip(c, p, key, cur, showLabel)
        if !home && !qc {
            a.contextGauge(c, p)
            a.qwPlStatusBar(c, p)
        }
    })
    ui.Spacer(c)
    // ...
})
```

**模型芯片修复前：**
```go
b := ui.ButtonBase(c).Height(29.3).Radius(radiusMd).PaddingStart(9.7).PaddingEnd(9.8).AlignItems(ui.Center).Label("Model: " + label)
// ...
ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg).MarginStart(m2If(ptype != "", float32(5), 0)).MaxLines(1).Ellipsis("…").MaxWidth(200)
ui.Icon(c, luChevronDown).Size(iconSize, iconSize).TextColor(p.Foreground).Opacity(0.4).MarginStart(4.9)
```

**修复后：**
```go
b := ui.ButtonBase(c).Height(29.3).Radius(radiusMd).PaddingStart(9.7).PaddingEnd(9.8).AlignItems(ui.Center).Label("Model: " + label).MinWidth(0).Shrink(1)
// ...
if showLabel || ptype == "" {
    ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg).MarginStart(m2If(ptype != "", float32(5), 0)).MaxLines(1).Ellipsis("…").MaxWidth(200).MinWidth(0)
}
if showLabel {
    ui.Icon(c, luChevronDown).Size(iconSize, iconSize).TextColor(p.Foreground).Opacity(0.4).MarginStart(4.9).Shrink(0)
}
```

### 问题 3: 主聊天列未设置最小宽度约束，窄窗口下 Dock 被推出屏幕

**文件**: `desktop-native/internal/app/mainpane.go`

**问题**：主聊天列使用 `ui.Column(c).Grow(1).FillHeight()`，但没有 `MinWidth(0).Clip()`。在窗口宽度为 820px 且侧边栏和 Dock 同时打开时，主列保持了其内容的 `min-content` 宽度（例如编写器工具栏、宽图片），导致 Dock 被推到窗口右边缘之外。Electron 版本的 `Layout.tsx` 使用了 `flex-1 min-w-0`，避免了该问题，但桌面端原生实现中缺少对应约束。

**修复**：为主列添加 `.MinWidth(0).Clip()`，使其在弹性布局中可以收缩并裁剪溢出内容，将剩余空间让给 Dock。

**修复前：**
```go
a.cgRevealFade(c, ui.Column(c).Grow(1).FillHeight(), cgRevContent).Children(func() {
```

**修复后：**
```go
// Layout.tsx's flex-1 min-w-0 overflow-hidden: without MinWidth(0) the
// column kept its content's min-content width (the composer toolbar, a
// wide image), so in a narrow window it pushed the dock past the
// window's right edge instead of giving up room to it.
a.cgRevealFade(c, ui.Column(c).Grow(1).MinWidth(0).Clip().FillHeight(), cgRevContent).Children(func() {
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3a638734` | fix(desktop-native): message images scale to the column width instead of being cropped |
| `568e6933` | fix(desktop-native): composer model label truncates with an ellipsis instead of being clipped |
| `b1591f59` | fix(desktop-native): narrow window shrinks the chat column instead of pushing the dock off-screen |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **图片显示不完整** | 中 | 用户消息、工具结果、推理输出中的图片被裁剪，无法查看完整图片 |
| **模型标签不可读** | 中 | 窄窗口下模型名称被生硬剪裁，没有省略号，用户无法确认当前选择的模型 |
| **Dock 不可访问** | 中 | 窄窗口下 Dock 被推出可视区域，用户无法使用插件、状态栏等功能 |
| **视觉布局混乱** | 低 | 聊天列与 Dock 竞争空间，整体布局在窄窗口下不稳定 |
| **用户体验受损** | 低至中 | 上述问题在特定窗口宽度或媒体富内容场景下触发，影响操作流畅性 |

## 经验教训

### 1. 弹性布局中必须显式设置收缩与溢出裁剪约束

CSS Flexbox 中弹性子项的默认 `min-width` 为 `auto`，这意味着子项不会收缩到低于其内容的 `min-content` 宽度。在 Go UI 中，需要使用 `MinWidth(0)` 和 `Clip()` 来模拟 `min-w-0` 与 `overflow-hidden`。本次三个问题均源于核心容器缺少这些约束。

**行动项**: 审查所有使用 `Grow(1)` 或参与弹性布局的 `Row`/`Column` 容器，确保在需要收缩时显式设置 `MinWidth(0).Clip()`。

### 2. 响应式布局的断点逻辑需要在本机端明确实现

Electron 版本依赖 Tailwind 的 `@container/toolbar` 查询来决定模型标签的显示。Go 实现没有容器查询能力，需要手动测量工具栏宽度并基于断点常量（`cmpToolbarLabelMin`）计算 `showLabel`。在移植布局逻辑时，必须明确每个响应式断点的实现方式，避免遗漏。

**行动项**: 建立响应式断点常量与工具函数，统一管理容器宽度检测逻辑，并在新组件中复用。

### 3. 图片自适应需要同时约束容器与图片本身

图片的百分比宽度必须相对于一个有限宽的父容器才能生效。只设置图片的 `MaxWidthPercent(100)` 而不限制父容器最大宽度，无法达到缩放效果。所有媒体渲染路径都应使用统一包装组件，确保外层容器始终具有 `MaxWidthPercent(100)`。

**行动项**: 提取统一的 `msgImageContainer` 或类似组件，强制包含 `MaxWidthPercent(100)`，避免各调用点遗漏。

### 4. 窄窗口和极端内容尺寸是回归测试的盲区

本次三个问题均只在窄窗口、宽图片或长模型名称等特定条件下触发，说明现有测试未覆盖极端尺寸场景。常规功能测试不会发现这类布局缺陷。

**行动项**: 在 UI 自动化测试中加入窗口尺寸矩阵（例如 820px、640px、320px），并构造宽图片、长模型名称等测试数据。

## 预防措施

### 短期
- [ ] 审查所有弹性布局容器，补充缺失的 `MinWidth(0).Clip()` 约束。
- [ ] 为消息图片渲染增加宽图（超过列宽）的测试用例，覆盖用户消息、工具结果、推理输出三个路径。
- [ ] 为编写器工具栏添加窄窗口回归测试，验证模型标签省略号截断与隐藏逻辑。
- [ ] 为主面板与 Dock 布局添加 820px 宽度下的集成测试，确保 Dock 不被推出屏幕。

### 长期
- [ ] 建立桌面端 UI 框架的 Flexbox 约束规范，要求弹性子项必须显式设置收缩属性。
- [ ] 引入容器查询或统一尺寸断点系统，替代手动测量工具栏宽度的分散逻辑。
- [ ] 将 Electron 版本和 Go 原生版本的关键布局做一致性对比测试，防止回归。
- [ ] 在 CI 中增加窗口尺寸矩阵截图对比，自动发现布局溢出和裁切问题。

## 相关文档

- `desktop-native/internal/app/messages_media.go` - 用户消息图片渲染，修复图片外层容器最大宽度
- `desktop-native/internal/app/messages_tool_ptc.go` - 工具结果图片渲染，修复图片外层容器最大宽度
- `desktop-native/internal/app/mz_tools.go` - MZ 工具片段图片渲染，修复图片外层容器最大宽度
- `desktop-native/internal/app/w5_reasoning.go` - 推理输出图片渲染，修复图片外层容器最大宽度
- `desktop-native/internal/app/composer.go` - 编写器工具栏与模型芯片，修复标签截断与响应式显示
- `desktop-native/internal/app/mainpane.go` - 主面板布局，修复主聊天列收缩与 Dock 溢出问题