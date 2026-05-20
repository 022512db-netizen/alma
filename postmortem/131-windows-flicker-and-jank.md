# Postmortem: Windows 下卡顿与闪烁

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-131 |
| **严重级别** | P1 - 高 (Windows 用户首次启动 + 流式输出体验) |
| **影响范围** | 所有 Windows 用户 |
| **发现时间** | 2026-05-21 (用户反馈) |
| **修复 Commits** | 1 个 |

## 事故描述

Windows 用户反馈两类问题：

1. **闪烁 (flicker)**：启动主窗口时出现短暂的白色闪屏；同样的现象出现在打开 Gallery、Lightbox、LiveCoding、Prompt App、Prompt App Shortcut 等窗口的瞬间。
2. **卡顿 (lag/jank)**：流式输出（streaming）期间整体 UI 反应明显慢于 macOS。

macOS 不出现以上现象。

## 根因分析

### 根因 1: 主窗口缺少 `show: false` + `ready-to-show` 防闪模式

`electron/main.ts:735` 的主窗口在创建时直接可见。BrowserWindow 在创建后会立即上屏，而 React 渲染、Tailwind CSS 解析、字体加载都需要数百毫秒。在 macOS 上由于 `vibrancy` / Liquid Glass 的过渡，闪烁不明显；但 Windows 的 DWM 会立刻绘制一个由 `backgroundColor` 填充的实色窗口，随后 HTML 的 `<body>` 因没有内联背景被绘制为浏览器默认白色，再被 Tailwind 的 dark 主题覆盖 — 用户看到的是 "dark → white → dark" 的闪烁。

被影响的窗口（创建时未使用 `show: false` + `ready-to-show`）：

- `createWindow()`（主窗口） — line 735
- `prompt-app-runner-open` 处理器中的 `promptAppWin` — line 1036
- `gallery-window-open` 处理器中的 `galleryWin` — line 2327
- `lightbox-window-open` 处理器中的 `lightboxWin` — line 2453
- `livecoding-window-open` 处理器中的 `liveCodingWin` — line 2555
- Prompt App Shortcut 触发的 `promptAppWin` — line 2769

对比 `settingsWin`、`shareWin`、`quickChatWin`、`permissionOverlayWin`、`inputBoxWindow` — 它们都正确使用了 `show: false` + `ready-to-show`，所以这些窗口不会闪。

### 根因 2: HTML 入口缺少内联背景色

所有渲染进程入口（`index.html`, `gallery.html`, `lightbox.html`, `livecoding.html`, `prompt-app-runner.html`, `settings.html`）的 `<head>` 都没有内联 `<style>` 设置 `html`/`body` 的背景色。

CSS 加载之前 Chromium 会用浏览器默认白色绘制 `body`，因此即使 BrowserWindow 的 `backgroundColor` 是 `#1a1a2e`，body 一旦渲染就立即把窗口涂白。这是在 `show: false` 防御之外的第二道防线：万一 `ready-to-show` 因为某种原因被绕过、或窗口已经在显示状态时切换路由，也不会闪。

`notifications.html` 已经有内联 style — 是参考实现。

### 根因 3: 流式动画使用 `filter: blur(...)`

`src/index.css:1055` 的 `streamingTextReveal` keyframes 在 0% / 50% / 100% 三个关键帧之间动画化 `filter: blur(2px) → blur(0.5px) → blur(0)`。该动画作用于 `.streaming-response > *` 所有新追加的块元素。

`filter: blur()` 的代价：

1. 强制每个流式块拥有自己的 **GPU 合成层**（多层缓冲）
2. 每帧都要执行一次实时的高斯模糊
3. 在 Windows 上 Chromium 走 ANGLE → D3D11 路径，blur 的代价显著高于 macOS 的 Metal/Skia
4. 流式过程中 streamdown 会快速追加新块，N 个块同时跑 blur 动画 → 帧率塌陷

最终表现：用户在 macOS 上看到平滑的流式渲染，在 Windows 上看到 5-15 FPS 的卡顿。

### 次要观察（未修，仅记录）

- `electron-liquid-glass` 已正确按 `process.platform === 'darwin'` 网关 — 不影响 Windows。
- 应用没有调用 `app.disableHardwareAcceleration()` — GPU 加速正常开启。
- `moreMenuWin`、`permissionOverlayWin` 使用 `transparent: true` + `'#00000000'`：这在 Windows 上会启用 WS_EX_LAYERED 强制软件合成，但这俩都是小型短生命周期的浮层菜单，代价可控；本次不动。
- `ChatMessageCard.tsx:947` 的 `backdrop-blur-[1px]` 仅出现在工具批准卡片上，频率低；本次不动。

## 修复方案

### 修复 1: 为所有可视窗口加上 `show: false` + `ready-to-show` + `paintWhenInitiallyHidden`

```typescript
// electron/main.ts (主窗口)
win = new BrowserWindow({
    // ...
    backgroundColor: isMac ? undefined : '#1a1a2e',
    show: false,
    paintWhenInitiallyHidden: true,
    // ...
});

win.once('ready-to-show', () => {
    if (!win || win.isDestroyed()) return;
    if (savedState?.isMaximized) win.maximize();  // 必须在 show 之前
    win.show();
});

// 兜底：极端情况下 ready-to-show 不触发，用 did-finish-load 也能上屏
win.webContents.once('did-finish-load', () => {
    if (win && !win.isDestroyed() && !win.isVisible()) {
        if (savedState?.isMaximized) win.maximize();
        win.show();
    }
});
```

`paintWhenInitiallyHidden: true` 确保 BrowserWindow 在隐藏状态下仍然渲染合成 — 这样 `ready-to-show` 才会按预期触发。

同样的模式应用到 `promptAppWin`（两处）、`galleryWin`、`lightboxWin`、`liveCodingWin`。

`maximize()` 移入 `ready-to-show` 处理器，避免 "正常尺寸 → 最大化" 这一帧也变成可见闪烁。

### 修复 2: HTML 入口注入内联深色背景

```html
<!-- index.html / gallery.html / lightbox.html / livecoding.html /
     prompt-app-runner.html / settings.html -->
<meta name="color-scheme" content="dark light" />
<title>Alma</title>
<style>html, body { background-color: #1a1a2e; margin: 0; }</style>
```

`color-scheme` 让 Chromium 把表单控件、滚动条、空白页都按深色绘制 — 包括 `loadURL` 失败重试期间的空白页。

`share.html` 未改动 — 该窗口可能在分享场景下使用浅色背景，待 UI 团队确认。

### 修复 3: 去掉 `streamingTextReveal` 的 `filter: blur`

```css
@keyframes streamingTextReveal {
    0%   { opacity: 0; transform: translateY(4px); }
    100% { opacity: 1; transform: translateY(0); }
}
```

`opacity` 和 `transform: translateY` 都是只走合成器、不重排不重绘的"廉价"属性，所有平台都几乎零成本。视觉上从 "向上飞入 + 去模糊" 变为 "向上淡入"，差异极小但对 Windows 帧率提升显著。

## 经验教训

### 1. 每一个 `new BrowserWindow` 都必须配 `show: false` + `ready-to-show`

文档里的"最佳实践"在 macOS 上几乎看不出差别，所以容易在新窗口里漏掉。但 Windows 用户会立刻看出闪屏。建议在代码审查时把"是否有 `ready-to-show`"列为 BrowserWindow 创建模式的强制项。

### 2. BrowserWindow 的 `backgroundColor` 不能替代 HTML 内联 `<style>`

它们是两层不同的画布：BrowserWindow 的 `backgroundColor` 在 webContents 还没拿到任何 HTML 之前绘制；一旦 HTML 出现，body 的默认（白色）背景会立即覆盖。两层都要设。

### 3. `filter: blur` 在 Windows 上是高成本动画

任何动画化 `filter`、`backdrop-filter`、`box-shadow` 的代码都应当问一句"这个真的需要动画吗？"。如果只是入场效果，`opacity + transform` 几乎总是更好的选择。要写酷炫的 blur 入场，至少加 `@media (prefers-reduced-motion: reduce) { animation: none; }`，并考虑用 `data-platform` 在 Windows 上降级。

## 代码审查清单

- [ ] 新 BrowserWindow 是否带 `show: false` + `ready-to-show` + `paintWhenInitiallyHidden`？
- [ ] HTML 入口是否有内联深色背景？
- [ ] 新 CSS 动画是否避开 `filter`、`backdrop-filter`、`box-shadow`？
- [ ] 跨平台测试是否真的在 Windows 上运行过？(macOS 上看不出来这些问题)

## 相关文档

- `postmortem/046-browserwindow-before-ready.md` — `app.whenReady()` 时序
- `postmortem/026-build-ci-crossplatform.md` — 跨平台构建
- `postmortem/019-streaming-delta-performance.md` — 流式输出性能
- `postmortem/129-chat-streaming-fade.md` — 流式 fade 动画的演进
