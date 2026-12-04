# Postmortem: Win98主题样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-164 |
| **严重级别** | P3 - 低（视觉样式瑕疵，不涉及功能或数据） |
| **影响范围** | 所有使用 Win98 主题的用户 |
| **发生时间** | 自 Win98 主题首次引入 ~ 2026-07-27 |
| **持续时间** | 自主题引入起，集中修复于当日 16 分钟内完成 |
| **修复 Commits** | 2 个 |

## 事故描述

Win98 主题在实现中存在多项视觉不准确问题，导致主题看起来不像真正的 Windows 98 原生界面。具体表现为：

1. **窗口框架轮廓缺失或错位**：真正的 Windows 98 窗口带有标准的凸起边框（外阴影+内阴影），但原主题未正确绘制这一轮廓。部分辅助弹出窗口（如“更多”菜单）错误地继承了全窗口的边框样式，出现多余的装饰框。

2. **标题栏与内容区间隙错误**：真正的 98 窗口在标题栏和客户区之间有一条 3px 的银色「呼吸间隙」，本主题的主区域标题栏高度为 28px，未包含这一间隙；侧边栏标题栏和设置面板标题栏也缺少相应间距。

3. **编辑器工具栏对齐偏差**：输入区域（composer）底部的发送/预览按钮组与上方的文本字段未右对齐，存在几像素的内缩，破坏界面整齐感。

4. **按钮形状错误**：发送按钮与滚动到底部按钮呈现现代 UI 的全圆角（pill）样式，而 Windows 98 按钮应为方形直角，且应具备凸起/凹陷的立体状态。

该问题从 Win98 主题首次交付时即已存在，历时一段时间后才被逐一修复，影响该主题所有使用场景。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-27 13:55 | 修复发送/滚动按钮的直角形状，解决 CSS 层叠优先级导致的圆角残留 | `2fca43df` |
| 2026-07-27 14:11 | 修复窗口框架轮廓、标题栏间隙、编辑器对齐 | `7d88cb09` |

## 根因分析

### 问题 1: 窗口框架轮廓：实现不准确且影响面错误

**文件**: `src/themes/win98.css`, `src/components/Layout.tsx`

**问题**：原主题在 `body` 上直接应用了窗口边框样式，导致整个页面所有区域（包括弹出菜单等辅助窗口）都有框架轮廓，不符合真正的 Windows 98 窗口特性。同时，主窗口的 `app-window-shell` 上未显式绘制该轮廓。

**修复方法**：在 `Layout.tsx` 主窗口外层容器添加 `app-window-shell` 类名，并在 CSS 中为 `.app-window-shell::after` 和 `.settings-shell::after` 添加固定定位的伪元素，通过 `box-shadow` 绘制标准的双层凸起边框。伪元素设置 `pointer-events: none` 和极高 `z-index`，保证视觉在上层但不影响交互。这确保只有主窗口和设置窗口具有正统的 98 框架，其他面板不受影响。

```css
/* 问题代码 — 可能位于 body 或全局范围，无针对性 */
/* 缺少对窗口外壳的精确绘制 */

/* 修复代码 */
:root[data-base46-theme='win98'] .app-window-shell::after,
:root[data-base46-theme='win98'] .settings-shell::after {
    content: '';
    position: fixed;
    inset: 0;
    pointer-events: none;
    z-index: 2147483647;
    box-shadow:
        inset -1px -1px var(--w98-window-frame),
        inset 1px 1px var(--w98-button-face),
        inset -2px -2px var(--w98-button-shadow),
        inset 2px 2px var(--w98-button-highlight);
}
```

### 问题 2: 标题栏与内容区间隙缺失

**文件**: `src/themes/win98.css`

**问题**：主区域标题栏 `.main-titlebar-frame` 高度固定为 28px，未包含 3px 的银色下间隙。侧边栏标题栏 (`.sidebar-titlebar-strip`) 和设置面板标题栏 (`.settings-shell .desktop-title-bar`) 下方也未添加该间隙。

**修复**：将 `.main-titlebar-frame` 高度从 28px 提升至 31px（28px 标题栏 + 3px 间隙视觉）。为侧边栏标题栏添加 `margin-bottom: 3px !important`，为设置面板标题栏添加 `margin-bottom: 3px`，从而在所有标题栏下提供一条透气的银色区域，完全复现真实 98 窗口的框架结构。

```css
/* 问题代码 */
.main-titlebar-frame {
    height: 28px !important;
    /* 无间隙 */
}

/* 修复代码 */
:root[data-base46-theme='win98'] .sidebar-titlebar-strip {
    margin-bottom: 3px !important;
}
:root[data-base46-theme='win98'] .settings-shell .desktop-title-bar {
    margin-bottom: 3px;
}
.main-titlebar-frame {
    height: 31px !important; /* 28px + 3px 间隙 */
}
```

### 问题 3: 编辑器工具栏按钮组未对齐

**文件**: `src/themes/win98.css`

**问题**：输入区域工具栏 `.prompt-toolbar` 拥有 `p-1` 的内边距，且其中的操作按钮群组自身还带有 `pr-0.5` 类的右内边距，导致发送/预览按钮簇相对于上方的输入框右边缘缩进若干像素，无法实现精确右对齐。

**修复**：通过 CSS 覆盖强制移除 `.prompt-toolbar` 的右内边距，并移除其内部带有 `pr-0.5` 元素的右内边距，使得工具栏右侧与输入框边缘完全对齐，视觉上整洁统一。

```css
/* 问题代码 */
/* .prompt-toolbar 存在 padding-right (p-1 包含) */
/* 内部按钮组存在 pr-0.5 */

/* 修复代码 */
:root[data-base46-theme='win98'] .prompt-toolbar {
    padding-right: 0 !important;
}
:root[data-base46-theme='win98'] .prompt-toolbar [class*='pr-0.5'] {
    padding-right: 0 !important;
}
```

### 问题 4: 发送/滚动按钮仍为圆形 — CSS 层叠重要性陷阱

**文件**: `src/index.css`, `src/themes/win98.css`

**问题**：Windows 98 风格要求按钮为直角矩形，且具有凸起/凹陷立体感。但系统中存在两处带有 `!important` 的圆形规则：

1. `index.css` 中在 `@layer components` 中为 `.scroll-to-bottom-button` 和 `.prompt-submit-button` 指定了 `border-radius: 999px !important`。
2. Tailwind 本身通过 `!rounded-full` 工具类在 `utilities` 层设置了 `!important` 的圆角。

根据 CSS 层叠规范，对于 `!important` 声明，**最早声明的层优先级最高**。这里的 `components` 层和 `utilities` 层均早于 Win98 主题的无层样式（非 `@layer` 声明），因此 Win98 的主题样式无论怎么写都无法覆盖这些圆形规则。原主题曾尝试在非层的 `win98.css` 中强行设置 `border-radius: 0 !important`，但被层叠规则反超而失效。

**修复**：采用双重策略彻底解决问题：

1. 在 `index.css` 的圆形规则中添加 `:not([data-base46-theme='win98'])` 选择器，直接豁免 Win98 主题，从根本上移除干扰。
2. 在 `win98.css` 中使用 `@layer theme` 包裹方形按钮规则。因 Tailwind 的 `theme` 层是所有层中声明最早的，在该层的 `!important` 规则可以覆盖 `components` 和 `utilities` 层的 `!important` 规则，提供最终的后备保障。同时为按钮添加真正的 98 风格立体边框 (`box-shadow: var(--w98-border-raised)`) 和按压态 (`box-shadow: var(--w98-border-sunken)`)。

```css
/* index.css 问题代码 — 全主题施加圆形 */
.scroll-to-bottom-button[data-slot='button'] {
    border-radius: 999px !important;
}
.prompt-submit-button[data-slot='button'],
.prompt-submit-btn[data-slot='button'] {
    border-radius: 9999px !important;
}

/* index.css 修复 — 豁免 Win98 */
:root:not([data-base46-theme='win98']) .scroll-to-bottom-button[data-slot='button'] {
    border-radius: 999px !important;
}
:root:not([data-base46-theme='win98']) .prompt-submit-button[data-slot='button'],
:root:not([data-base46-theme='win98']) .prompt-submit-btn[data-slot='button'] {
    border-radius: 9999px !important;
}

/* win98.css 修复 — 使用 @layer theme 确保直角生效 */
@layer theme {
    :root[data-base46-theme='win98'] .prompt-submit-button,
    :root[data-base46-theme='win98'] .prompt-submit-btn,
    :root[data-base46-theme='win98'] .scroll-to-bottom-button {
        border-radius: 0 !important;
        background: var(--w98-surface) !important;
    }
}
/* 额外的立体按钮样式省略... */
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2fca43df` | 修复发送/滚动按钮圆角 → 直角，解决 CSS 层叠优先级导致样式失效问题，并添加 98 风格立体按钮态 |
| `7d88cb09` | 修复窗口框架轮廓只作用于主窗口、标题栏与内容区 3px 间隙、编辑器工具栏按钮组精确对齐 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉失真** | 低 | 窗口缺少标准 98 框架，按钮为现代圆角风格，标题栏紧贴内容 |
| **风格不一致** | 低 | 不同窗口区域框架轮廓出现错位，部分弹出菜单多余边框 |
| **界面不精致** | 低 | 编辑器按钮组未对齐，降低整体细腻度 |
| **功能无影响** | 无 | 功能完整，仅为视觉样式问题 |

## 经验教训

### 1. CSS 层叠与重要性规则的深层理解是主题开发的基础

本次事故的核心是 **`!important` 在 `@layer` 中的优先级逆转**：开发者往往直觉认为 `!important` 声明会覆盖一切，但层叠模型中最早声明的层优先级最高。本主题的直角样式因为位于无层样式表中，无法对抗 Tailwind 的 `utilities` 层和框架的 `components` 层中的 `!important` 圆角规则。这导致样式失效，且开发者难以快速定位原因。

**行动项**:
- 在主题样式文档中明确标注项目中存在的 CSS 层（如 Tailwind 的 `base`, `components`, `utilities`），以及 `!important` 的层叠优先规则。
- 新增主题周边按钮样式时，优先在 `@layer theme` 或通过豁免选择器（如 `:not([data-theme])`）隔离，避免与现有层冲突。

### 2. 高保真复古主题需要像素级的细节验证

Windows 98 窗口框架由多个像素的边框、内阴影、外阴影组合构成，标题栏与内容区的间隙、按钮立体感等细节缺一不可。初始实现时这些细节被忽略，导致主题虽然能工作，但缺乏“真实感”。

**行动项**:
- 为 Win98 及其他复古主题建立视觉对照检查表（边框、间距、按钮状态、滚动条等），在 PR 模板中作为自检项。
- 考虑引入截图回归测试，自动对比关键组件的渲染与参考图像。

### 3. 样式隔离需要同时考虑选择器特异性与层叠上下文

原先在 `body` 或全局范围添加框架轮廓导致所有浮层继承，本应只应用于主窗口。样式作用的粒度需要精确到具体的容器（如 `.app-window-shell`），并且使用伪元素而非实际 DOM 避免布局扰动。

**行动项**:
- 主题相关的全局样式应尽量通过属性选择器（如 `[data-base46-theme]`）限定作用域，避免污染非期望区域。
- 绘制装饰性框架推荐使用 `position: fixed` + `pointer-events: none` 的伪元素，既保证视觉层级，又不影响交互和滚动。

## 预防措施

### 短期
- [ ] 审查所有主题的按钮、输入框、面板组件，确保没有遗留类似的圆角/阴影冲突。
- [ ] 为 Win98 主题添加端到端视觉审查记录，至少覆盖窗口框架、标题栏、编辑器、滚动按钮的样式截图。
- [ ] 在 `index.css` 中注释说明 `@layer components` 中对特定按钮的样式具有高优先级，以及对主题豁免的原因。

### 长期
- [ ] 建立主题开发规范，明确样式覆盖的推荐层级（如尽量使用 `@layer theme` 或层外的主题文件）。
- [ ] 集成视觉回归测试工具（如 Chromatic, Percy），对多主题下的关键组件进行自动对比。
- [ ] 系统性地梳理所有存在的 `!important` 声明，评估是否存在可被更合理选择器取代的使用场景，减少层叠冲突风险。

## 相关文档

- `src/themes/win98.css` — Win98 主题的所有样式定义，包含边框、间隙、按钮等修复细节。
- `src/components/Layout.tsx` — 主窗口布局组件，添加 `app-window-shell` 类以承载窗口框架。
- `src/index.css` — 全局基础样式，其中组件层定义了原圆角规则并针对 Win98 进行豁免。