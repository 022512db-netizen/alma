# Postmortem: 复古窗口圆角渲染修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-177 |
| **严重级别** | P3 - 一般 (视觉缺陷) |
| **影响范围** | 所有使用 Win98、WinXP、Longhorn 复古主题的用户 |
| **发生时间** | 2026-07-30 |
| **持续时间** | 约 3.5 小时 (从首次修复到最后一次提交) |
| **修复 Commits** | 7 个 |

## 事故描述

复古 Windows 主题（Win98、WinXP、Longhorn）的窗口圆角渲染存在多个视觉缺陷：窗口顶部本应呈现的圆角（XP 下 8px、Longhorn 下 6px）被错误显示为直角或被锯齿/缺口破坏，窗口框架的 1px 深色边框未能跟随圆角弧线，标题栏区域出现白色缺口，XP 风格窗口控件未按原作准确绘制，以及标签页点击时缺少虚线焦点框等。这些问题的根源在于全局样式重置策略不彻底、CSS 裁剪特性被误解、原生 Liquid Glass 层污染了透明窗口角落，以及圆角的几何实现方案经历了多个错误中间态。事故期间，用户会看到与经典的 Windows XP / 98 / Longhorn 视觉风格严重不符的渲染结果，严重影响了复古主题的沉浸性和准确性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-30 16:25 | 第一轮修复：全局清零所有圆角，为 WinXP 添加准确 SVG 窗口控件 | `c77a1bb8` |
| 2026-07-30 17:00 | 修复侧边栏激活行高度跳动和窗口角缺口（内侧圆弧补丁） | `117dc5cb` |
| 2026-07-30 19:39 | 尝试使用 clip-path 统一圆角并移除双弧线锯齿 | `8ec693c2` |
| 2026-07-30 19:44 | 让 body 自身承载圆角和边框，消除双弧线；增加标签按压和焦点样式 | `cbb53097` |
| 2026-07-30 19:49 | 发现并修复 Liquid Glass 原生层导致的窗口角直角穿透 | `d8c0cd0a` |
| 2026-07-30 19:53 | 用 clip-path 替代 overflow:hidden 实现窗口裁剪，并修复标签鼠标点击无焦点框 | `acc346be` |
| 2026-07-30 19:58 | 将窗口顶部的 1px 边框线改为跟随圆角的独立 overlay，消除直线破边 | `4200da8c` |

## 根因分析

### 问题 1：全局圆角未彻底清除，XP/Longhorn 上杂散圆角不断复现

**文件**: `src/themes/win98.css`, `src/themes/winxp.css`, `src/themes/longhorn.css`

在最初的实现中，仅对 `data-base46-theme='win98'` 的选择器进行了全局 `border-radius: 0 !important;` 清零，WinXP 和 Longhorn 并未被强制清零。导致 mac-layout 中自带的圆角规则和 Tailwind 工具类产生的圆角持续在 XP/Longhorn 上出现（如输入框、按钮、弹出菜单等），破坏了复古主题“以直线条为主”的视觉语言。

**问题代码**：
```css
/* 仅 win98 做了全局圆角清零 - 范围不足 */
:root[data-base46-theme='win98'] *,
:root[data-base46-theme='win98'] *::before,
:root[data-base46-theme='win98'] *::after {
    border-radius: 0 !important;
}
```

**修复**：
将全局圆角清零的选择器扩展到整家族 (`win98` / `winxp` / `longhorn`)，并在此基础上让每个主题再用等特异性 `!important` 重新添加各自许可的圆角值（XP 为 3px / 8px，Longhorn 为 4–6px）。

```css
/* 家族级清零 - winxp、longhorn 也受控 */
:root:is([data-base46-theme='win98'], [data-base46-theme='winxp'], [data-base46-theme='longhorn']) *,
:root:is([data-base46-theme='win98'], [data-base46-theme='winxp'], [data-base46-theme='longhorn']) *::before,
:root:is([data-base46-theme='win98'], [data-base46-theme='winxp'], [data-base46-theme='longhorn']) *::after {
    border-radius: 0 !important;
}

/* XP 中许可的圆角 */
:root[data-base46-theme='winxp'] [data-slot='button']:not([data-button-variant='ghost']):not([data-button-variant='link']),
:root[data-base46-theme='winxp'] .win98-window-controls button {
    border-radius: 3px !important;
}
```

---

### 问题 2：Window Frame 圆角几何所有者的混乱——双弧线产生锯齿

**文件**: `src/themes/winxp.css`

早期尝试让标题条（`.sidebar-titlebar-strip` 等）自己携带 `border-radius` 和边框线，同时用 `clip-path` 裁剪 body。两套独立渲染的 8px 弧线叠加在一起，产生了视觉锯齿。同理，body 上的 `border` 与 `clip-path` 的边缘也会相互对抗。

**问题代码** (部分)：
```css
/* 标题条自己同时承担圆角和边框 */
.sidebar-titlebar-strip {
    border-left: 1px solid #0831d9;
    border-top-left-radius: 8px !important;
}
.desktop-title-bar {
    border-right: 1px solid #001ea0;
    border-top-right-radius: 8px !important;
}
body {
    clip-path: inset(0 round 8px 8px 0 0);
}
```

**修复**：
让 **body 成为单一的圆角几何所有者**：body 自身携带 `border-radius` + `overflow: hidden`（后改用 `clip-path`）实现裁剪，并用 `::before` 伪元素绘制 1px 边框线，确保整个窗口只有一个抗锯齿后的 8px 弧线，无叠加。

```css
/* body 自身统一绘制圆角，并移除条带上的所有边框 */
:root[data-base46-theme='winxp'] body:has(.app-window-shell) {
    position: relative;
    overflow: hidden;
    border-radius: 8px 8px 0 0 !important;
    border: none; /* 边框由 ::before 绘制 */
}
.sidebar-titlebar-strip, .desktop-title-bar {
    border: none; /* 不再自己画线 */
}
```

---

### 问题 3：`overflow:hidden` 在 body 上的裁剪无效——圆角再次变方

**文件**: `src/themes/winxp.css`, `src/themes/longhorn.css`

CSS 规范中，根元素（body）上的 `overflow` 属性会**传播到视口**，它从不裁剪 body 自身的盒子。因此即使对 body 设置了 `overflow: hidden` 和 `border-radius`，其内部超出圆角区域的内容仍然可见，导致窗口角落再次出现方形缺口。

**问题代码**：
```css
body {
    overflow: hidden;
    border-radius: 8px 8px 0 0 !important;
}
```

**修复**：
使用 `clip-path: inset(0 round 8px 8px 0 0);` 替代 `overflow:hidden`。`clip-path` 会将整个子树（包括 `position: fixed` 的子孙）裁剪到同样的圆角边界框中，并且不会传播到视口。

```css
/* 用 clip-path 直接裁剪整个窗口树 */
body:has(.app-window-shell) {
    position: relative;
    clip-path: inset(0 round 8px 8px 0 0);
    border-radius: 8px 8px 0 0 !important;
    border: none;
}
```

---

### 问题 4：原生 Liquid Glass 层在透明窗口后添加了 `cornerRadius: 26` 的材质

**文件**: `electron/main.ts`

`electron-liquid-glass` 库在窗口背后创建一块原生材质视图，其圆角半径固定为 26px。对于复古主题中绘制的 8px（XP）或 6px（Longhorn）圆角，该层会填补圆角弧外部的楔形区域，使屏幕上呈现为方形角落或“被咬了一口”的效果。CSS 无法裁剪或遮盖此原生层，因为它位于网页透明度之**后**。

**修复**：
在检测到任何复古主题已配置时，完全跳过 Liquid Glass 层的创建，让复古主题自身在纯透明矩形上绘制它们的窗口 chrome。

```typescript
// 电子侧代码
function applyLiquidGlassEffect(targetWindow: BrowserWindow) {
    if (isWin98ConfiguredAnywhere()) {
        return; // 复古主题下不添加原生玻璃层
    }
    // ...
}
```

---

### 问题 5：点击鼠标切换标签无经典虚线焦点框

**文件**: `src/themes/win98.css`, `src/themes/winxp.css`

XP/98 原版样式中，用鼠标点击标签也会显示虚线焦点框（dotted marquee）。项目中早期使用 `:focus-visible` 触发器，但鼠标点击不会设置 `:focus-visible`，导致点击后无任何视觉反馈。

**问题代码**：
```css
.tab-strip .tab:focus-visible, .tab-strip .tab:active {
    outline: 1px dotted var(--w98-window-frame);
}
```

**修复**：
将伪类改为 `:focus`，使键盘聚焦和鼠标点击聚焦都能获得虚线框。

```css
/* 使用 :focus 而非 :focus-visible */
.tab-strip .tab:focus, .tab-strip .tab:active {
    outline: 1px dotted var(--w98-window-frame);
}
```

---

### 问题 6：激活行的高度跳动与不准确的 XP 窗口控件

**文件**: `src/themes/winxp.css`

- 侧边栏的 ghost 行在未被激活时没有 border，激活时通过 `box-shadow: inset 0 0 0 1px` 添加选中色调，这导致了 2px 的高度变化。  
- XP 窗口控件（最小化/最大化/关闭）使用了简化的 CSS 渐变近似，而不是真实的 XP.css 21px SVG 瓦片，视觉效果不准确。

**修复**：
- Ghost 行始终保持 1px 透明边框，激活时仅改变颜色，保持尺寸恒定。
- 窗口控件改为精确的内联 XML 格式 SVG 背景，隐藏原来的通用图标，实现原作相同的渐变和像素级细节。

```css
/* 保持边框宽度不变，仅着色 */
[data-active] {
    border: 1px solid #2a5bb4;
    box-shadow: none; /* 不再用 box-shadow 模拟边框 */
}

/* 按钮使用纯 SVG 背景 */
.win98-window-controls button:first-child {
    background-image: url("data:image/svg+xml;charset=utf-8,...");
}
.win98-window-controls button svg {
    display: none; /* 隐藏旧的通用图标 */
}
```

---

### 问题 7：窗口顶部的 1px 深色边框线未能跟随圆角弧线

**文件**: `src/themes/winxp.css`, `src/themes/longhorn.css`

最初尝试用 body 自身的 `border` 或 `box-shadow` 绘制顶部框架线，但由于 `clip-path` 的边缘抗锯齿会削弱边框颜色，且 `border` 绘制在标题条下方，会被 full-bleed 的标题条覆盖，导致角落处直线破边。

**修复**：
使用 `position: fixed` 的 `::before` 伪元素叠加层，携带 `box-shadow: inset 0 0 0 1px` 和 `border-radius`，并用 `mask-image` 限制在标题栏区域，使其精确位于标题条上方，弧形无缝。

```css
body:has(.app-window-shell)::before {
    content: '';
    position: fixed;
    inset: 0;
    pointer-events: none;
    z-index: 2147483647;
    border-radius: 8px 8px 0 0 !important;
    box-shadow: inset 0 0 0 1px #0831d9;
    -webkit-mask-image: linear-gradient(180deg, #000 0, #000 29px, transparent 29px);
}
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c77a1bb8` | 家族级圆角清零；XP 窗口控件转为原生 SVG 瓦片；XP 失焦时淡化框架 |
| `117dc5cb` | 激活行保持 1px 边框宽度不变；窗口顶角添加弧形遮罩补丁 |
| `8ec693c2` | 移除双弧线方案，转由 body 统一掌控圆角；用 clip-path 替代 overflow |
| `cbb53097` | body 自身成为圆角几何载体（border-radius + overflow）；标签按压反馈和焦点框 |
| `d8c0cd0a` | 复古主题下禁用原生 Liquid Glass 层，消除直角穿透 |
| `acc346be` | 用 clip-path 代替 overflow:hidden 实现真实窗口裁剪；鼠标点击标签显示虚线框 |
| `4200da8c` | 窗口顶部 1px 边框线改为固定 overlay，跟随圆角弧线无破边 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| 视觉失真 | 中 | 窗口圆角区域出现方形缺口、锯齿和白色楔形空缺，与预期复古外观严重不符 |
| 交互反馈缺失 | 低 | 标签页点击时无虚线焦点框，不符合规范 |
| 布局跳动 | 低 | 侧边栏行在激活时发生高度变化，造成视觉抖动 |
| 风格准确性下降 | 低 | 窗口控件近似绘制而非原作 SVG，细节丢失 |

## 经验教训

### 1. 全局样式重置需要作用域完整覆盖

全局圆角清零曾仅覆盖 Win98，而 XP 和 Longhorn 被遗漏，导致 mac-layout 的圆角样式不断回归。当引入家族级主题时，公共归零规则必须是最宽泛的选择器，而非单个主题受限。

**行动项**: 对所有共享基础样式的主题系列，应建立统一的“消毒”样式表，采用 `:is()` 或 `:where()` 精确控制家族成员；并通过 CSS 变量或标记约束各主题自行添加回圆角。

### 2. 牢记 CSS 裁剪的边界情况

`overflow:hidden` 在根元素上会传播到视口，无法裁剪 body 自身内容；`clip-path` 则可以裁剪固定定位后代，但也可能切断内部的固定元素。在追求像素级复古边框时，须仔细测试这些行为。

**行动项**: 在代码审查中，针对使用 `overflow: hidden` 于 `body` 或 `html` 的场景触发警告，并留下注释说明为何不选择 `clip-path` 或如何抵消传播效应。

### 3. 原生层与 Web 层的协作需显式开关

Electron 的原生 Liquid Glass 材质层在透明窗口背后添加了不可控圆角，与任何自绘圆角的 Web 内容都会冲突。未来任何引入原生叠加层的特性，都必须评估对自定义主题的影响，并提供基于主题配置的停用接口。

**行动项**: 在应用启动和主题切换时，集中管理所有原生窗口装饰（包括玻璃层、振动器等），确保存在主题感知的跳过逻辑。

### 4. 圆角几何必须是单一来源

多个元素各自渲染部分圆角（Strip 负责标题圆角和边框，body 负责裁剪）会导致多重抗锯齿叠积产生视觉条纹。正确的做法是让**一个主容器**同时负责圆角、裁剪和边框绘制。

**行动项**: 制定 UI 圆角绘制规范：凡需要裁剪并以边框收边的现代或复古窗口，一律由最外层容器单个元素控制几何，其他元素保持方形并完全延伸至边缘，以避免双重曲线。

## 预防措施

### 短期
- [ ] 增加对三大复古主题的视觉回归测试，覆盖窗口角落裁剪、边框跟随、控件样式
- [ ] 补充 CSS 注释，对 `overflow` / `clip-path` / `border-radius` 的组合写明设计意图
- [ ] 在主题切换热重载时自动检测 Liquid Glass 状态并更新

### 长期
- [ ] 建立主题开发 Checklist，包含圆角处理、原生层影响、焦点样式等条目
- [ ] 引入 Storybook 或 Chromatic 自动化截图对比，对主题关键组件进行像素级回归监控
- [ ] 抽象出一个“窗口圆角裁剪”工具 mixin 或 CSS 生成器，统一各主题的 body 裁剪和边框绘制逻辑，避免重复发明

## 相关文档

- `src/themes/win98.css` - 家族级圆角清零及 Win98 主题的基础样式
- `src/themes/winxp.css` - WinXP 主题的圆角、边框、窗口控件及焦点反馈样式
- `src/themes/longhorn.css` - Longhorn 主题的对应圆角及窗口框架样式
- `electron/main.ts` - Liquid Glass 原生层的主题感知控制逻辑