# Postmortem: WinXP悬停与标签页视觉效果修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-180 |
| **严重级别** | P3 - 一般 (视觉一致性问题) |
| **影响范围** | 所有使用 WinXP 主题的用户；主要涉及模型选择器、标签页、开关、下拉选择器及窗口框架 |
| **发生时间** | 2026-07-30 16:55 ~ 2026-07-30 20:11 |
| **持续时间** | 约 3 小时 16 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

WinXP 主题在多个交互元素上存在视觉缺陷，导致用户体验下降且与 Windows XP 经典外观不一致。主要现象包括：

1. **模型选择器悬停不可见**：在浅色调的 Luna 面板中，使用 `bg-muted/50` 等工具类的高亮行由于 `muted` 映射为白色，导致悬停高亮完全透明，用户无法看到当前选中行。
2. **标签页样式错误**：活动标签缺少白色底色、橙色顶部亮边和槽口阴影；悬停标签不显示橙色指示条；按下状态无 XP 经典渐变和无焦点虚线框。
3. **切换开关渲染错误**：原本应显示为 XP 复选框的开关被强制应用了药丸形状的圆角，与系统原生控件相悖。
4. **下拉箭头粗糙**：选择框的下拉图标使用了像素风 SVG，悬停变色时存在大量分离路径，视觉上过于粗糙，且未垂直居中。
5. **窗口标题栏被框架包裹**：`body::after` 的叠加层遮罩了整个窗口区域，导致标题栏 Luna 渐变被框架内层光晕线条截断，标题栏变为“框中框”，而非 XP 原生的无边距设计。
6. **侧边栏悬停高度抖动**：悬停行应用了边框变化，导致行高发生 1‑2px 跳动。
7. **非激活窗口褪色不完整**：控件瓷砖（如窗口控制按钮）在窗口失焦时未能与标题栏和边框同步褪色。

该问题虽然不影响核心功能，但严重违背了 WinXP 主题的像素级还原要求，对追求视觉真实感的用户造成困扰。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-30 16:55 | 批量视觉修复：开关渲染为复选框、悬停可见性、窗口框架遮罩、下拉箭头重绘、标签页部分修复 | `8f8626b4` |
| 2026-07-30 20:11 | 追加修复：模型选取器悬停彻底解决、标签页完全对齐参考视频 | `a2610b75` |

## 根因分析

### 问题 1：模型选择器与列表行悬停不可见

**文件**: `src/themes/winxp.css`

**问题**：应用中多处列表组件（如命令面板、模型选择器）使用 Tailwind 的 `bg-muted/50`、`bg-muted/60` 等透明度工具类来实现悬停高亮。但在 WinXP 主题中，`muted` 被映射为纯白色 `#ffffff`，叠加透明度后仍为近乎白色。在白色 Luna 背景上，高亮完全消失，形成“白色覆盖白色”的隐形效果。

**修复**：显式拦截所有包含 `bg-muted/` 透明度后缀的工具类，强制应用 Luna 主题的淡蓝色高亮色。

```css
/* 问题代码 — 依赖全局 muted 映射，导致白色 */
:root[data-base46-theme='winxp'] [data-slot='command-item']:hover {
    /* 仅对直接选择器生效，未覆盖 bg-muted/NN 工具类 */
}

/* 修复代码 */
:root[data-base46-theme='winxp'] [data-slot='command-item'][data-selected='true'],
:root[data-base46-theme='winxp'] [data-slot='command-item'][aria-selected='true'],
:root[data-base46-theme='winxp'] [data-slot='command-item']:hover,
/* 直接捕获所有 bg-muted/透明度组合，强制可见的高亮背景 */
:root[data-base46-theme='winxp'] [class*='bg-muted/50'],
:root[data-base46-theme='winxp'] [class*='bg-muted/60'],
:root[data-base46-theme='winxp'] [class*='bg-muted/40'],
:root[data-base46-theme='winxp'] [class*='bg-muted/30'] {
    background-color: rgba(49, 106, 197, 0.15);
}
```

---

### 问题 2：标签页未遵循参考视频的 XP 视觉规范

**文件**: `src/themes/winxp.css`

**问题**：活动标签仅有一个简单的 `inset 0 3px #e56717` 内部阴影，缺少：
- 白色面部（`#fcfcfe`）
- 顶部 1px 橙色亮边（`#e68b2c`）
- 内部明亮槽口阴影（`inset 0 2px #ffc73c`）
- 相对 `z-index` 提升以避免边框重叠
- 悬停标签完全无任何反馈
- 按下状态无渐变加深和点状选框

**修复**：完整对齐 XP.css 参考实现，补充 hover、active 和 active 专属样式。

```css
/* 问题代码 */
:root[data-base46-theme='winxp'] .win98-tab-strip .win98-tab-active {
    box-shadow: inset 0 3px #e56717;
}

/* 修复代码 — 参照参考视频的完整样式 */
:root[data-base46-theme='winxp'] .win98-tab-strip .win98-tab:hover {
    border-top: 1px solid #e68b2c;
    box-shadow: inset 0 2px #ffc73c;
}
:root[data-base46-theme='winxp'] .win98-tab-strip .win98-tab:not(:disabled):active {
    background: linear-gradient(180deg, #cdcac3, #e3e3db 8%, #e5e5de 94%, #f2f2f1);
}
:root[data-base46-theme='winxp'] .win98-tab-strip .win98-tab-active {
    background: #fcfcfe;
    border-color: #919b9c;
    border-top: 1px solid #e68b2c;
    box-shadow: inset 0 2px #ffc73c;
    font-weight: 400;
    position: relative;
    z-index: 8;
    margin-top: -2px;
    padding-bottom: 6px;
}
```

---

### 问题 3：切换开关错误渲染为药丸形状

**文件**: `src/themes/winxp.css`

**问题**：初始版本对整个 `role='switch'` 及其内部 span 强制应用 `border-radius: 9999px !important`，将本应显示为 XP 风格复选框的控件变成现代风格的椭圆形开关。XP 无开关组件，正确的呈现应为方形复选框。

**修复**：直接移除圆角覆盖规则，使组件回退至基础方形样式，由其他规则继续控制边框和颜色。

```css
/* 问题代码 */
:root[data-base46-theme='winxp'] [role='switch'],
:root[data-base46-theme='winxp'] [role='switch'] > span {
    border-radius: 9999px !important;
}

/* 修复代码 — 完全删除上述规则，不再强制圆角 */
```

---

### 问题 4：选择框下拉箭头粗糙且悬停变色实现臃肿

**文件**: `src/themes/winxp.css`

**问题**：`select-trigger` 的下拉图标使用了一张完全由 `<path>` 绘制的 15×17 像素风 SVG，包含数百段硬边缘路径，且悬停状态又提供了另一张独立 SVG。这不仅导致视觉粗糙，还缺乏 XP 时期应有的柔和渐变按钮风格，且未垂直居中。

**修复**：用单张 18×18 的现代 SVG 替换，包含 Luna 渐变背景、1px 内边高光修饰，以及经过抗锯齿处理的圆角粗描边 V 形箭头。背景定位调整为垂直居中。

```css
/* 问题代码 — 像素风 PNG 转化的路径 SVG */
background-image: url("data:image/svg+xml;charset=utf-8,%3Csvg ... shape-rendering='crispEdges'...");
background-position: top 2px right 2px;

/* 修复代码 — 平滑 Luna 渐变 + 清晰矢量箭头 */
background-image: url("data:image/svg+xml;charset=utf-8,<svg xmlns='http://www.w3.org/2000/svg' width='18' height='18' viewBox='0 0 18 18'>
    <defs><linearGradient id='g' ...><stop offset='0' stop-color='#e6eefe'/>...</linearGradient></defs>
    <rect x='0.5' y='0.5' width='17' height='17' rx='2.5' fill='url(#g)' stroke='#9ab0dd'/>
    <rect x='1.5' y='1.5' width='15' height='15' rx='2' fill='none' stroke='rgba(255,255,255,0.75)'/>
    <path d='M5.2 7.2 L9 11 L12.8 7.2' fill='none' stroke='#3f5a8f' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'/>
</svg>");
background-position: center right 3px;
background-size: 18px 18px;
```

悬停状态同样替换为对应的高亮渐变 SVG，保持风格统一。

---

### 问题 5：窗口框架错误包裹标题栏

**文件**: `src/themes/winxp.css`

**问题**：`body::after` 伪元素用于绘制整个窗口的外框和内层光影。但该元素覆盖了整个窗口区域（包括标题栏），导致标题栏的 Luna 渐变被框架的内侧线条水平切断，形成多余的“框中框”。在 XP 实际界面中，标题栏渐变应延伸到窗口最外缘，仅由最外层的 1px 边界包围。

**修复**：使用 CSS Mask 技术，在标题栏区域（行 1‑29）仅保留 1px 的垂直线和水平线，将内部填充部分完全透明化，使框架仅作为外边界装饰，不再干扰标题栏。

```css
/* 修复代码 — 新增 mask 规则 */
-webkit-mask-image:
    linear-gradient(180deg, #000 0, #000 1px, transparent 1px, transparent 29px, #000 29px),
    linear-gradient(90deg, #000 0, #000 1px, transparent 1px, transparent calc(100% - 1px), #000 calc(100% - 1px));
mask-image: ...;
-webkit-mask-composite: source-over;
mask-composite: add;
```

---

### 问题 6：侧边栏悬停时行高变化

**文件**: `src/themes/winxp.css`

**问题**：侧边栏按钮在悬停或激活状态时使用了 `border: 1px solid #2a5bb4` 和 `outline`，添加/移除 1px 边框导致元素高度变化，引起明显的视觉抖动。

**修复**：将可见边线改为 `inset` 内阴影，保持元素盒模型尺寸不变。原有边框被移除，改用 `box-shadow: inset 0 0 0 1px #2a5bb4`，同时保证圆角正确。

```css
/* 问题代码 */
:root[data-base46-theme='winxp'] [class*='dark:bg-sidebar'][class*='m-2'] [data-slot='button'][data-active]:hover {
    background: #316ac5;
    border: 1px solid #2a5bb4;
    ...
}

/* 修复代码 */
:root[data-base46-theme='winxp'] ... [data-active]:hover {
    background: #316ac5;
    background-image: none;
    border: none;
    border-radius: 3px;
    box-shadow: inset 0 0 0 1px #2a5bb4;
    ...
}
```

---

### 问题 7：非激活窗口控件褪色不完整

**文件**: `src/themes/winxp.css`

**问题**：当窗口失去焦点时，标题栏和框架会通过全局滤镜褪色，但窗口控制按钮（最小化、最大化、关闭）仍保持完全饱和状态，与褪色的标题栏不协调。

**修复**：为 `.win98-window-controls button` 在 `[data-win98-blurred]` 状态下应用与标题栏一致的 `saturate(0.35) brightness(1.12)` 滤镜，实现同步褪色。

```css
/* 修复代码 */
:root[data-base46-theme='winxp'][data-win98-blurred] .win98-window-controls button {
    filter: saturate(0.35) brightness(1.12);
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8f8626b4` | 批量修复：开关复选框化、模型/输出行悬停可见、窗口框架遮罩隔离、选择框下拉图标重绘、标签页结构对齐、侧边栏高度稳定、失焦褪色联动 |
| `a2610b75` | 彻底解决模型选取器 `bg-muted` 隐形问题；标签页 hover/active 完全遵循参考视频的橙色亮边和渐变特征 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉不可见** | 高 | 模型选择器、命令面板等关键交互行悬停时无反馈，操作迷失 |
| **一致性问题** | 中 | 标签页缺少 XP 经典视觉指示，用户无法清晰区分当前选项卡 |
| **组件错误** | 中 | 切换开关错误显示为现代药丸形状，偏离 XP 原生体验 |
| **视觉粗糙** | 低 | 选择框箭头锯齿感强烈，未垂直居中 |
| **布局缺陷** | 低 | 窗口标题栏被框架条纹截断，效果不达标 |
| **交互抖动** | 低 | 侧边栏悬停时行高跳动 |
| **褪色不一致** | 低 | 失焦窗口控件过于鲜艳，与其他元素不协调 |

## 经验教训

### 1. 主题工具类映射需进行像素级视觉审查

`bg-muted` 等语义化工具类在不同主题下的实际显色可能完全不可见。仅依赖全局 DS 映射极易在浅色/自定义主题中产生隐形元素。

**行动项**：建立“主题关键交互清单”（悬停、选中、禁用、失焦），在新主题上线前进行手动审查或基于截图差分进行自动化验证。

### 2. XP 主题等高保真复古风格必须与参考源严格对齐

标签页的橙色边缘、内部槽口阴影等细节是 XP 视觉识别的重要组成部分。单凭记忆或简化实现会导致显著偏离。

**行动项**：为每个高保真主题维护一份“参考截图 + CSS 签出表”，作为视觉验收标准。

### 3. 任何 `border`/`outline` 的状态变化必须检查盒模型稳定性

在悬停/激活时增加边框会直接改变元素高度，引发布局抖动。优先使用 `box-shadow` 内嵌描边来保证尺寸稳定。

**行动项**：在 CSS 规范中增加“状态边线应使用 inset box-shadow”的原则，并在 CI 中通过样式扫描检测可能引起布局偏移的 border 变化。

### 4. 窗口级遮罩/框架装饰应与内容分离开

`body::after` 等全局遮罩很容易无差别覆盖所有区域。使用 CSS Mask 进行局部剔除是实现复杂窗口装饰的正确方式。

**行动项**：将窗口框架绘制逻辑抽象为独立的“窗口镶边”模块，提供可配置的遮罩参数，避免每次调整波及标题栏。

## 预防措施

### 短期
- [ ] 审查所有使用 `bg-muted` / `text-muted` 工具类的元素在 WinXP 主题下的可读性，添加显式安全底色
- [ ] 依照参考视频逐项核对其他可能缺失的交互状态（按钮按下的凹陷、禁用控件灰度、焦点点线框）
- [ ] 为侧边栏、列表项添加 `box-sizing` 和 `min-height` 锁定，防止未来类似边框导致的高度变化

### 长期
- [ ] 建立跨主题视觉回归测试流水线（Playwright 截图对比），至少覆盖悬停、点击、焦点等状态
- [ ] 将主题相关的特殊覆盖规则从巨型 CSS 文件中拆分为独立模块，提高可维护性
- [ ] 开发“XP 主题检查清单”文档，包含每个控件的标准样式与当前实现差异，作为持续迭代的基线

## 相关文档

- `src/themes/winxp.css` — WinXP 主题样式表，所有视觉修复的核心文件

---