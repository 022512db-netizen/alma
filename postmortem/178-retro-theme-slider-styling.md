# Postmortem: 复古主题滑块样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-178 |
| **严重级别** | P3 - 低 (视觉样式偏差) |
| **影响范围** | 所有使用 Win98、WinXP、Longhorn 等复古主题，且页面中包含滑块 (`input[type="range"]` / Radix Slider) 的用户 |
| **发生时间** | 2026-07-30 (UI 样式长期偏离修复前) |
| **持续时间** | 约 47 分钟 (2026-07-30 20:06 ~ 20:53) |
| **修复 Commits** | 3 个 |

## 事故描述

在复古主题（Win98、WinXP、Longhorn）环境下，`<input type="range">` 滑块控件与 Radix UI 滑块组件存在多项视觉缺陷，导致其外观与真实操作系统原生控件差异明显：

1. **原生外观残留**：复古主题的 CSS 未使用 `appearance: none` 移除浏览器默认滑块样式，导致原生平台的虚线轨道装饰（如 macOS 下的虚线）穿透主题层，覆盖在自定义缩略图之上，出现“双重轨道”的渲染错误。
2. **轨道尺寸与样式失真**：
   - Win98 / Longhorn 主题下的轨道被错误地渲染为 8px 高的凹陷白底通道，而真实 98 系列应为 2px 黑线 + 蚀刻阴影。
   - WinXP 主题下轨道为 4px 粗箱体，且错误使用了垂直方向的边框变体，与 XP 原生的 2px 蚀刻凹槽完全不符。
3. **缩略图造型错误**：WinXP 下缩略图为普通渐变圆角矩形，而非像素级还原的绿色盾牌图标；Win98 下缩略图为简单凸起方块，缺少尖角“本垒板”银色滑块特征。
4. **焦点轮廓误伤**：通用的 `input:focus` 虚线外框（`outline: 1px dotted`）覆盖了整个 `range` 控件，在滑块周围产生不协调的虚线矩形，破坏控件整体感。
5. **缩略图未居中**：在某些皮肤中，缩略图在轨道垂直方向上存在偏移，视觉重心失衡。

该问题直接影响产品对复古 UI 拟真度的核心体验承诺，虽无功能或数据风险，但显著降低了主题还原的精确度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-30 20:06 | 修复通用 widget 滑块：移除原生外观，重绘 XP/Longhorn 轨道并居中缩略图 | `899bafd3` |
| 2026-07-30 20:27 | 精确还原 WinXP 滑块：2px 蚀刻凹槽轨道 + 绿色盾牌缩略图 SVG，排除焦点虚线 | `1114cc82` |
| 2026-07-30 20:53 | 精确还原 Win98 滑块：2px 黑线轨道 + 银色尖头缩略图 SVG，统一 Radix 与 widget 样式 | `eb4f397d` |

## 根因分析

### 问题 1: 未移除原生外观，导致平台默认样式叠加

**文件**: `src/components/generative-ui/assemble-document.ts`

**问题**：复古主题皮肤直接为 `input[type=range]` 绘制自定义背景、边框和阴影，但未设置 `-webkit-appearance: none; appearance: none;`，浏览器继续渲染自身的原生轨道装饰（例如 Chrome 下默认的灰色虚线轨道），该装饰叠加在主题绘制的内容之上，造成“鬼影”轨道穿过缩略图。

```css
/* 问题代码 - 通用复古皮肤（第一个 diff 删除部分） */
input[type="range"] {
  height: 4px; background: transparent;
  border-left: 1px solid #f3f2ea; border-bottom: 1px solid #f3f2ea;
  box-shadow: 1px 0 0 #fff, 1px 1px 0 #fff, 0 1px 0 #fff, -1px 0 0 #a9a9a9, -1px -1px 0 #a9a9a9, 0 -1px 0 #a9a9a9, -1px 1px 0 #fff, 1px -1px #a9a9a9;
}
```

**修复**：显式声明 `appearance: none`，并将元素高度提升至与缩略图一致，取消所有边框与阴影，将轨道绘制任务完全交给 `::-webkit-slider-runnable-track` 伪元素。

```css
/* 修复代码 */
input[type="range"] {
  -webkit-appearance: none; appearance: none;
  height: 21px; background: transparent; border: none; box-shadow: none; padding: 0;
}
input[type="range"]::-webkit-slider-runnable-track {
  height: 4px; background: #ffffff; border: 1px solid #9d9d8f; border-radius: 2px;
  box-shadow: inset 1px 1px rgba(0,0,0,0.12);
}
```

### 问题 2: WinXP 轨道尺寸与蚀刻效果错误

**文件**: `src/components/generative-ui/assemble-document.ts`, `src/themes/winxp.css`

**问题**：原始 WinXP 主题对滑块的轨道定义为一个 4px 高的块，使用了为垂直控件设计的边框/阴影组合（例如 `border-left`、`border-bottom`），完全没有体现 XP 原生的 2px 凹槽蚀刻感。Radix 滑块的轨道同样使用了错误的边框顺序。

```css
/* 问题代码 — WinXP widget skin 第一版修复后仍存在的偏差 */
input[type="range"]::-webkit-slider-runnable-track {
  height: 4px; background: #ffffff; border: 1px solid #9d9d8f; border-radius: 2px;
  box-shadow: inset 1px 1px rgba(0,0,0,0.12);
}
```

**修复**：参照 XP.css 规范，将轨道设为 2px 高，背景色 `#ecebe4`，并利用精密的 8 方向 `box-shadow` 模拟出 `#f3f2ea` 与 `#9d9c99` 构成的蚀刻线条。Radix 滑块的轨道样式完全同步为相同规则。

```css
/* 修复代码 — WinXP widget skin */
input[type="range"]::-webkit-slider-runnable-track {
  width:100%; height:2px; box-sizing:border-box; background:#ecebe4;
  border-right:1px solid #f3f2ea; border-bottom:1px solid #f3f2ea; border-radius:2px;
  box-shadow:
    1px 0 0 #fff, 1px 1px 0 #fff, 0 1px 0 #fff,
    -1px 0 0 #9d9c99, -1px -1px 0 #9d9c99, 0 -1px 0 #9d9c99,
    -1px 1px 0 #fff, 1px -1px #9d9c99;
}
```

### 问题 3: WinXP 缩略图非像素级还原

**文件**: `src/components/generative-ui/assemble-document.ts`

**问题**：XP 皮肤使用的是一个简单的白→蓝渐变圆角矩形，与真实 XP 的绿色“盾牌”图标缩略图相差甚远，边框和阴影也非原始样式。

```css
/* 问题代码 */
input[type="range"]::-webkit-slider-thumb {
  width: 11px; height: 21px; border-radius: 2px;
  background: linear-gradient(90deg, #e6eefe, #c4d6f7 45%, #a6c0ef);
  border: 1px solid #9ab0dd; box-shadow: inset 0 1px rgba(255,255,255,0.75);
}
```

**修复**：用内联 SVG（data URI）替换背景，精确绘制出带暗角、灰边、绿色过渡的 11×21 像素艺术图标。移除 `border` 与 `box-shadow`，仅依赖 SVG 自身色彩。同时 Radix 滑块缩略图也换用同一 SVG。

```css
/* 修复代码 */
input[type="range"]::-webkit-slider-thumb {
  -webkit-appearance: none; appearance: none;
  width: 11px; height: 21px; margin-top: -10px; border: none; border-radius: 0;
  background: url("data:image/svg+xml;charset=utf-8,%3Csvg xmlns='http://www.w3.org/2000/svg'...") no-repeat;
  box-shadow: none;
}
```

### 问题 4: Win98 轨道与缩略图严重偏离 98.css 标准

**文件**: `src/components/generative-ui/assemble-document.ts`, `src/themes/win98.css`

**问题**：Win98 主题下，轨道被渲染为一个 8px 高的白色凹陷容器（`box-shadow: inset -1px -1px #ffffff, inset 1px 1px #808080, ...`），缩略图为普通灰色凸起矩形（`box-shadow: inset -1px -1px #0a0a0a, inset 1px 1px #ffffff, ...`），与 Windows 98 经典的 2px 黑线轨道及银色尖头滑块完全不符。Radix 滑块存在同样偏差。

```css
/* 问题代码 — Win98 widget skin */
input[type="range"] {
  height: 8px; background: #ffffff;
  box-shadow: inset -1px -1px #ffffff, inset 1px 1px #808080, inset -2px -2px #dfdfdf, inset 2px 2px #0a0a0a;
}
input[type="range"]::-webkit-slider-thumb {
  width: 11px; height: 21px; border-radius: 0; background: #c0c0c0;
  box-shadow: inset -1px -1px #0a0a0a, inset 1px 1px #ffffff, inset -2px -2px #808080, inset 2px 2px #dfdfdf;
}
```

**修复**：完全采用 98.css 设计语言：
- 轨道：2px 纯黑底色，附加 8 向蚀刻阴影（`1px 0 0 #fff, …, -1px 0 0 #a9a9a9, …`) 形成经典的灰色刻痕黑线。
- 缩略图：替换为内联 SVG，绘制出 98 风格的尖角银色“本垒板”形状，包含白色、银色、灰色和黑色四个层级。
- 同时调整 `margin-top` 使缩略图垂直居中于 2px 轨道。

```css
/* 修复代码 — Win98 widget skin */
input[type="range"] {
  -webkit-appearance: none; appearance: none;
  height: 21px; background: transparent; border: none; box-shadow: none; padding: 0;
}
input[type="range"]::-webkit-slider-runnable-track {
  height: 2px; background: #000; border-right: 1px solid grey; border-bottom: 1px solid grey;
  box-shadow: 1px 0 0 #fff, 1px 1px 0 #fff, 0 1px 0 #fff, -1px 0 0 #a9a9a9, -1px -1px 0 #a9a9a9, 0 -1px 0 #a9a9a9, -1px 1px 0 #fff, 1px -1px #a9a9a9;
}
input[type="range"]::-webkit-slider-thumb {
  -webkit-appearance: none; appearance: none;
  width: 11px; height: 21px; margin-top: -10px; border: none; border-radius: 0;
  background: url("data:image/svg+xml;charset=utf-8,%3Csvg width='11' height='21' ... ");
  box-shadow: none;
}
```

### 问题 5: 控件获取焦点时出现不当虚线矩形轮廓

**文件**: `src/components/generative-ui/assemble-document.ts`

**问题**：通用焦点样式 `input:focus { outline: 1px dotted #000; }` 或 `input:focus { outline: 1px dotted #0a0a0a; }` 对 `input[type=range]` 同样生效，导致滑块周围绘制出一个与复古主题完全不协调的矩形虚线框，尤其当该框包裹整个控件而非仅轨道时，极大破坏视觉沉浸感。

```css
/* 问题代码 — 通用焦点样式波及 range */
input:focus, textarea:focus, select:focus { outline: 1px dotted #000; outline-offset: -4px; }
```

**修复**：在 `input[type="range"]` 上显式屏蔽焦点轮廓，避免虚线矩形出现。同时保留其他输入控件焦点提示。

```css
input[type="range"]:focus { outline: none; }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `899bafd3` | fix(themes): widget range inputs — appearance:none, real XP track, centered thumb |
| `1114cc82` | fix(winxp): the real XP slider — green shield thumb on the 2px etched groove |
| `eb4f397d` | fix(win98): the real 98 slider — pointed silver thumb on the 2px black line |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉偏差** | 低 | 滑块轨道、缩略图形状与真实操作系统不符，影响复古拟真体验 |
| **渲染混乱** | 低 | 原生轨道装饰叠加导致双重轨道，缩略图被虚线遮盖 |
| **焦点样式** | 低 | 焦点虚线轮廓破坏控件整体感 |
| **缩略图偏移** | 低 | 部分主题下缩略图未垂直居中，视觉失衡 |

## 经验教训

### 1. 自定义表单控件时务必重置原生外观

在设计任何复古/拟真主题时，一旦对 `<input>` 或 `<progress>` 等控件进行深度样式定制，必须设置 `appearance: none` 彻底关闭浏览器自身的渲染，否则平台默认装饰（如 macOS 虚线轨道、Windows 默认槽位）会穿透到自定义层之上，产生不可控的视觉错误。此问题在混合使用伪元素 `::-webkit-slider-runnable-track` 时尤为突出。

**行动项**: 对所有复古主题的自定义表单控件进行审查，确保已清除原生外观。建立主题开发检查表，将“是否已添加 `appearance: none`”列为必检项。

### 2. 复古主题必须精确对齐参考实现

单纯的“看起来像”远不能满足用户期望，必须与目标操作系统的精确像素规范对齐。轨道高度、蚀刻阴影公式、缩略图上的每个像素点、焦点处理等均需通过逐像素比对真实系统（或权威参考如 98.css、XP.css）来保证。本次问题暴露了早期复刻时仅凭印象而非对照原实现进行绘制的风险。

**行动项**: 为每个复古主题建立参考源文件（如截图、规范库链接），在主题迭代时必须将产出与参考源进行像素级 diff 对比，并作为 Code Review 的一部分。

### 3. 避免全局焦点样式泄漏到特定控件

当全局定义了 `input:focus` 等通用样式后，若对 `range` 等控件有独特的设计约束，必须通过更高优先级选择器或显式覆盖来排除。虚线焦点轮廓在标准 Windows 主题中不存在于滑块上，保留它反而破坏了拟真度。

**行动项**: 梳理全局焦点、轮廓样式，对 `range`、`progress`、`meter` 等易受影响的控件增加专门的测试示例，确保视觉效果符合主题预期。

## 预防措施

### 短期
- [ ] 对 `assemble-document.ts` 中所有滑块相关样式进行回归审查，确保所有复古皮肤均已应用 `appearance:none` 和正确的轨道缩略图规则。
- [ ] 在 Chrome / Edge / Firefox 中分别验证 Win98、WinXP、Longhorn 主题下的滑块展示，确认无原生残余元素。
- [ ] 为 `input[type="range"]:focus` 添加视觉回归测试截图。

### 长期
- [ ] 建立复古主题组件库的自动像素对比测试流程（使用 Playwright 或 Chromatic），与真实 OS 截图进行 diff。
- [ ] 将所有内联 SVG 缩略图抽象为主题常量，便于维护和复用。
- [ ] 为主题开发者提供规范的“滑块轨道蚀刻阴影” mixin，避免手动重复复杂的 box-shadow 公式造成错误。

## 相关文档

- `src/components/generative-ui/assemble-document.ts` - 复古主题 widget 滑块样式定义（包含 Win98/XP/Longhorn 的 input[type=range] 与 Radix 皮肤）
- `src/themes/winxp.css` - WinXP 主题下 Radix 滑块的轨道与缩略图样式
- `src/themes/win98.css` - Win98 主题下 Radix 滑块的轨道与缩略图样式