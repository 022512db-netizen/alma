# Postmortem: macOS Liquid Glass 视觉效果回退修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-132 |
| **严重级别** | P2 - 高优先级（核心视觉体验回退，影响 macOS 端主界面与多个子窗口） |
| **影响范围** | 所有在 macOS 上使用启用 Liquid Glass / vibrancy 视觉效果的窗口，包括主窗口、Prompt App Runner（常规打开与快捷方式打开）、Gallery、Lightbox、Live Coding，以及相关 HTML 入口页面 |
| **发生时间** | 2026-05-21 |
| **持续时间** | 约 7 分钟 21 秒 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故是一次 **macOS 平台特定的视觉效果回退**。此前为解决 Windows 首屏白屏/闪烁问题，引入了两类跨平台修改：一是在所有 `BrowserWindow` 上统一启用 `show: false`、`paintWhenInitiallyHidden: true` 和 `ready-to-show` 延迟显示逻辑；二是在多个 HTML 入口文件中加入了内联不透明背景色与 `color-scheme` 元标签。这两类改动在 Windows/Linux 上用于规避窗口初次渲染时的白色闪烁，但在 macOS 上破坏了 Liquid Glass 的前提条件。

具体表现为：

1. **圆角失效**：`applyLiquidGlassEffect()` 在 `did-finish-load` 后通过 `glass.addView(win.getNativeWindowHandle(), { cornerRadius: 26 })` 依附到原生窗口时，目标 `NSWindow` 尚未真正显示到屏幕上，导致圆角设置无法稳定生效。
2. **玻璃效果被遮挡**：HTML 中新增的 `background-color: #1a1a2e` 与 `<meta name="color-scheme" content="dark light">` 迫使 Chromium 在根层绘制不透明背景，覆盖了原本应透出的 macOS 透明窗口与 Liquid Glass 视图。
3. **影响范围广**：问题不仅影响主窗口，也影响所有复用同一视觉模型的子窗口，因此属于平台级 UI 回退，而非单点页面缺陷。

该问题不涉及数据错误或安全风险，但直接降低了 macOS 端的产品一致性与视觉质量，影响用户对原生质感、窗口边角与玻璃层次感的感知，因此定级为 **P2**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-21 02:44:42 +0800 | 修复 macOS 窗口显示时机，恢复 Liquid Glass 圆角生效条件 | `3b5a4a12` |
| 2026-05-21 02:52:03 +0800 | 移除 HTML 内联不透明背景与 `color-scheme`，恢复透明根画布 | `5a0b83d8` |

## 根因分析

### 核心问题：将 Windows 的首屏闪烁防御策略无差别推广到 macOS

本次事故的根因不是单一代码错误，而是 **平台渲染模型差异被忽略**。Windows/Linux 依赖延迟显示与预设背景色来避免初始白屏，而 macOS 的透明窗口、vibrancy 与 Liquid Glass 依赖窗口已上屏、且渲染根层保持透明。将同一套“防闪烁”方案直接应用到 macOS，导致了两个层面的破坏：

- **窗口生命周期层面**：Liquid Glass 绑定需要一个已经显示过的 `NSWindow`，但 `show: false` 改变了窗口首次出现的时序。
- **渲染层级层面**：HTML 根节点内联背景与 `color-scheme` 触发的用户代理层画布绘制，覆盖了本应透出的原生玻璃层。

### 问题 1: BrowserWindow 延迟显示破坏 macOS Liquid Glass 圆角附着时机

**文件**: `electron/main.ts`

**问题**：  
为修复 Windows 首屏白屏，主窗口及多个子窗口统一改成了隐藏创建、等待 `ready-to-show` 后再显示：

- `show: false`
- `paintWhenInitiallyHidden: true`
- `ready-to-show` 时调用 `win.show()`

这在 Windows/Linux 上通常是正确策略，但在 macOS 上，`electron-liquid-glass` 的 `addView()` / `cornerRadius` 依赖目标 `NSWindow` 至少已经被显示过一次。若窗口自创建到 `did-finish-load` 期间始终处于未显示状态，则 NSView 实际附着到“尚未上屏”的窗口，导致圆角无法稳定保留。

这个问题影响了所有调用 Liquid Glass 效果的窗口，而不仅是主窗口，因此形成了系统性回退。

```typescript
// 问题代码
show: false,
paintWhenInitiallyHidden: true,

win.once('ready-to-show', () => {
    if (!win || win.isDestroyed()) return;
    // Restore maximized BEFORE show to avoid a visible resize.
    if (savedState?.isMaximized) {
        win.maximize();
    }
    win.show();
});

// Fallback: if ready-to-show never fires (rare — e.g. blank navigation
// failures), still surface the window once content finishes loading so the
// app doesn't appear hung.
win.webContents.once('did-finish-load', () => {
    if (win && !win.isDestroyed() && !win.isVisible()) {
        if (savedState?.isMaximized) win.maximize();
        win.show();
    }
});
```

**修复**：  
修复方案是将显示策略改为 **按平台分支**：

- macOS：恢复原始“立即显示”路径，保证 `NSWindow` 处于已上屏状态；
- Windows/Linux：继续使用 `show: false` + `ready-to-show`，保留防白屏收益。

这不是简单“回退改动”，而是明确承认不同平台的渲染约束不同，并让窗口生命周期与平台效果库的要求对齐。

```typescript
// 修复代码
show: isMac,
paintWhenInitiallyHidden: !isMac,

if (isMac) {
    // macOS path — preserve original behavior so Liquid Glass corner
    // radius applies to an on-screen NSWindow.
    if (savedState?.isMaximized) {
        win.maximize();
    }
} else {
    win.once('ready-to-show', () => {
        if (!win || win.isDestroyed()) return;
        // Restore maximized BEFORE show to avoid a visible resize.
        if (savedState?.isMaximized) {
            win.maximize();
        }
        win.show();
    });

    // Fallback: if ready-to-show never fires (rare — e.g. blank
    // navigation failures), still surface the window once content
    // finishes loading so the app doesn't appear hung.
    win.webContents.once('did-finish-load', () => {
        if (win && !win.isDestroyed() && !win.isVisible()) {
            if (savedState?.isMaximized) win.maximize();
            win.show();
        }
    });
}
```

同类问题也同时存在于其他使用 Liquid Glass 的子窗口。以下模式在多个窗口构造处被统一修复：

```typescript
// 问题代码
show: false,
paintWhenInitiallyHidden: true,

promptAppWin.once('ready-to-show', () => {
    if (!promptAppWin.isDestroyed()) promptAppWin.show();
});
```

```typescript
// 修复代码
show: isMacPromptApp,
paintWhenInitiallyHidden: !isMacPromptApp,

if (!isMacPromptApp) {
    promptAppWin.once('ready-to-show', () => {
        if (!promptAppWin.isDestroyed()) promptAppWin.show();
    });
}
```

同样的修复逻辑还应用于：

- `prompt-app-runner-open`
- `gallery-window-open`
- `lightbox-window-open`
- `livecoding-window-open`
- `openPromptAppRunnerFromShortcut`

这说明问题根因属于 **共享窗口创建策略设计错误**，而非某一个页面或某一个窗口的局部实现错误。

---

### 问题 2: HTML 内联不透明背景遮挡透明窗口与 Liquid Glass 图层

**文件**: `index.html`, `gallery.html`, `lightbox.html`, `livecoding.html`, `prompt-app-runner.html`, `settings.html`

**问题**：  
为减少 Windows 在 CSS 尚未加载完成前出现的白色底色，多个 HTML 入口被加入了：

- `<meta name="color-scheme" content="dark light" />`
- `<style>html, body { background-color: #1a1a2e; margin: 0; }</style>`

这在普通不透明窗口中可能可接受，但对 macOS 的透明窗口是破坏性的：

1. 项目已有 `src/index.css` 将 `html, body` 设为透明，目的是让原生玻璃层透出；
2. 内联的深色背景直接与该透明设计冲突；
3. 更严重的是，`color-scheme: dark` 会让 Chromium 在用户代理层绘制不透明根画布，这一层高于普通 CSS 透明背景的语义，导致即使后续 CSS 设为 `transparent`，也无法恢复底层玻璃可见性。

以主入口页为例，问题代码如下：

```html
<!-- 问题代码 -->
<meta name="color-scheme" content="dark light" />
<title>Alma</title>
<style>
    /* Match the BrowserWindow backgroundColor so the renderer never
       paints a white frame between window-show and CSS load on
       Windows/Linux. Tailwind's dark theme overrides this once
       loaded. */
    html, body { background-color: #1a1a2e; margin: 0; }
</style>
```

在其他入口文件中，问题代码形式一致，例如：

```html
<!-- 问题代码 -->
<meta name="color-scheme" content="dark light" />
<title>Alma Gallery</title>
<style>html, body { background-color: #1a1a2e; margin: 0; }</style>
```

**修复**：  
直接移除这些跨平台注入的内联背景与 `color-scheme`，恢复项目原本基于 CSS 的透明根节点策略。由于 Windows/Linux 已经通过 `show:false + ready-to-show` 避免了“CSS 未加载前窗口已显示”的场景，因此这些 HTML 级别兜底本身已经变得冗余。

```html
<!-- 修复代码 -->
<title>Alma</title>
```

```html
<!-- 修复代码 -->
<title>Alma Gallery</title>
```

相同修复应用于以下页面：

- `gallery.html`
- `index.html`
- `lightbox.html`
- `livecoding.html`
- `prompt-app-runner.html`
- `settings.html`

这说明问题不是“某个页面样式异常”，而是 **入口模板层统一策略与平台透明渲染机制冲突**。

---

### 问题 3: 缺少“平台特定视觉契约”的回归验证

**文件**: `electron/main.ts` 与各 HTML 入口文件（间接反映）

**问题**：  
从两次修复可以看出，之前的改动都出于合理目标——减少 Windows 白屏/闪烁——但没有为 macOS 建立对应的视觉契约验证，例如：

- 窗口首次创建后，圆角是否仍然存在；
- 透明窗口下，根层是否仍为透明；
- `color-scheme` 是否触发了 Chromium 的不透明 root canvas；
- 所有调用 `applyLiquidGlassEffect` 的窗口是否共享同样的约束。

换言之，问题本质上是 **缺乏“跨平台共享优化”的平台回归边界**。  
一项针对 Windows 体验的修复，在没有 macOS 视觉回归测试的情况下扩散到所有窗口和所有入口页，最终引入系统性 UI 回退。

这一问题没有单独通过代码片段体现，但从修复范围可明确看出：同一缺陷模式同时影响主窗口、多个功能窗口和多个 HTML 入口，表明工程流程上缺少平台差异保护。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3b5a4a12` | fix(macos): restore Liquid Glass corner radius |
| `5a0b83d8` | fix(macos): restore Liquid Glass — remove HTML inline opaque bg |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **主窗口视觉回退** | 高 | macOS 主窗口的 Liquid Glass 圆角与玻璃感失效或明显减弱 |
| **子窗口视觉回退** | 高 | Prompt App Runner、Gallery、Lightbox、Live Coding 等窗口出现相同问题 |
| **平台一致性受损** | 中 | macOS 原生风格与设计预期不一致，用户感知为“界面变厚重/不透明/边角不自然” |
| **品牌体验下降** | 中 | 玻璃材质与透明层次是产品设计的重要组成，失效后影响整体质感 |
| **功能可用性影响** | 低 | 不影响核心业务功能与数据正确性，但影响使用体验与产品完成度 |

## 经验教训

### 1. 跨平台 UI 优化不能使用“一刀切”策略

Windows 的白屏治理方式不应默认适用于 macOS。  
对于 Electron 应用，窗口显示时机、透明背景、原生材质、Chromium 根画布绘制方式在不同平台上差异很大。只要涉及：

- `transparent`
- `backgroundColor`
- `show`
- `paintWhenInitiallyHidden`
- `ready-to-show`
- `color-scheme`

就必须按平台分别评估。

**行动项**: 建立 BrowserWindow 创建参数的“按平台审查清单”，任何全局窗口策略修改必须明确列出 macOS / Windows / Linux 的差异行为。

### 2. 视觉效果库通常依赖严格的窗口生命周期前提

`electron-liquid-glass` 并不是纯 CSS 效果，而是依赖原生窗口句柄与视图附着时机。  
这类原生效果库的正确性往往取决于：

- 窗口是否已创建；
- 窗口是否已上屏；
- 视图附着时机是否晚于某个事件；
- 宿主窗口是否保持透明。

如果不把这些前提写成显式约束，就很容易被“看似无害”的通用优化破坏。

**行动项**: 为 `applyLiquidGlassEffect()` 补充文档说明，明确“必须绑定到已上屏的 macOS NSWindow”这一约束，并在相关窗口创建逻辑旁添加注释与断言式校验。

### 3. HTML 入口层的兜底样式会直接影响原生窗口视觉模型

入口 HTML 里的内联样式和元标签并非“仅影响首屏闪烁”的局部优化，它们会改变 Chromium 根层的绘制行为，甚至覆盖下层原生透明材质。  
尤其是 `color-scheme`，它不仅影响表单控件主题，还可能触发用户代理层根画布绘制，因此在透明窗口场景下风险较高。

**行动项**: 制定入口 HTML 变更规范：透明窗口页面禁止添加不透明根背景；新增 `color-scheme`、根样式或 preload 首屏兜底时，必须做 macOS 透明窗口验证。

## 预防措施

### 短期
- [ ] 为所有启用 Liquid Glass 的窗口补充手动回归清单：主窗口、Prompt App Runner、Gallery、Lightbox、Live Coding
- [ ] 增加 macOS 视觉冒烟测试，验证窗口圆角、透明根背景与玻璃层是否可见
- [ ] 在 `electron/main.ts` 中统一封装窗口创建策略，避免各窗口重复复制平台分支逻辑
- [ ] 检查所有 HTML 入口文件，确认不存在新的不透明根背景或 `color-scheme` 注入

### 长期
- [ ] 建立跨平台窗口渲染架构规范，明确 Windows/Linux 的防闪烁方案与 macOS 的透明/玻璃方案必须分离设计
- [ ] 引入可截图比对的 E2E 视觉回归测试，覆盖透明窗口、圆角、vibrancy/Liquid Glass 等关键视觉特征
- [ ] 对 BrowserWindow 配置与入口 HTML 模板建立 lint / review checklist，防止平台不兼容参数再次被统一下发
- [ ] 将“原生效果依赖的生命周期前提”沉淀为开发文档和公共 API 约束，而非隐性知识

## 相关文档

- `electron/main.ts` - 主窗口与多个子窗口的创建逻辑，包含 `show`、`paintWhenInitiallyHidden`、`ready-to-show` 的平台分支修复
- `index.html` - 主应用入口 HTML，移除 `color-scheme` 与内联不透明背景
- `gallery.html` - Gallery 窗口入口 HTML，移除影响透明渲染的内联配置
- `lightbox.html` - Lightbox 窗口入口 HTML，移除影响 Liquid Glass 的根层背景
- `livecoding.html` - Live Coding 窗口入口 HTML，恢复透明入口
- `prompt-app-runner.html` - Prompt App Runner 入口 HTML，移除不透明背景与 `color-scheme`
- `settings.html` - Settings 入口 HTML，移除统一注入的根层样式配置