# Postmortem: 停靠栏和标签页布局对齐修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-179 |
| **严重级别** | P3 - 轻微 (视觉瑕疵) |
| **影响范围** | 使用 Win98 / WinXP / Longhorn 主题且打开右侧停靠栏（artifact dock）的用户 |
| **发生时间** | 2026-07-30 16:56 ~ 2026-07-30 21:02 |
| **持续时间** | 约 4 小时 6 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

在复古主题（Win98、WinXP、Longhorn）下，当用户打开右侧停靠栏（右侧面板）时，标题栏与下方标签页区域之间出现多处视觉对齐问题：

- **标题栏高度偏移**：WinXP 主题的停靠栏标题条与左侧标题栏不在同一水平线上，出现明显接缝。
- **标题栏下方异常白缝**：标题栏下方原本设计为“呼吸间隙”的位置，因透明 margin 导致停靠面板白色背景穿透，显示为一道明亮的缝隙。
- **标签行与标题栏存在多余间距**：布局与经典窗口风格不符，标题栏与标签行之间存在不应有的空隙。
- **XP 主题圆角残缺**：标题栏左右上角的圆角显示不自然，像两块拼贴补丁，边缘不平滑。
- **分隔线穿透标题栏**：WinXP 和 Longhorn 主题下，停靠栏左侧的内凹分隔线顶部 1~2 像素错误地延伸进标题栏区域内。
- **主题短暂完全损坏**：在一次修复分隔线时，错误插入 CSS 规则导致 WinXP 主题标题栏渐变消失、整体视觉崩坏（持续约 6 分钟）。

问题仅影响界面美观，不涉及功能故障或数据安全，但严重损害了复古主题的还原度和用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-30 16:56 | 修复 WinXP 停靠栏标题条高度，使其与左侧标题栏网格对齐 | `2e67aa4f` |
| 2026-07-30 17:03 | 修复标题栏下方呼吸间隙颜色，用表面色填充透明缝隙 | `dbaa21e3` |
| 2026-07-30 17:09 | 主要修复：移除标题栏与标签行的多余间隙，改由分隔线处理；XP 圆角改为标题条自身绘制 | `31016f20` |
| 2026-07-30 20:56 | 为各主题单独设置分隔线起始位置，适配不同标题栏高度 | `e9d306d3` |
| 2026-07-30 21:02 | 紧急修复：修正上一提交中 CSS 规则插入位置错误导致的主题崩坏 | `2b1d2ead` |

## 根因分析

### 问题 1：多主题共享样式未覆盖特定尺寸，导致 WinXP 标题栏偏移

**文件**: `src/themes/winxp.css`

**问题**：.win98-dock-band 在 win98.css 中被定义为 26px 高度、2px margin-top，而 WinXP 主题已将桌面标题条和侧边栏条带修改为 28px 高度、1px margin-top。当停靠栏打开时，dock band 仍继承 win98 的尺寸，导致标题栏在停靠栏区域与左侧条带产生 1px 的高低错位，视觉上形成断裂。

```css
/* 问题代码：winxp.css 中未覆盖 dock band 尺寸，继承了 win98 的 26px + 2px */
/* win98.css 中的公共规则 */
[data-right-dock] .win98-dock-band {
    flex: 0 0 26px;
    margin-top: 2px;
    /* ... */
}
```

**修复**：为 WinXP 主题的停靠栏条带显式指定与左侧标题条一致的网格参数，使整个标题栏在水平方向保持连续。

```css
/* 修复代码：添加 winxp 专用覆盖 */
:root[data-base46-theme='winxp'] [data-right-dock] .win98-dock-band {
    flex: 0 0 28px;
    height: 28px;
    margin-top: 1px;
}
```

### 问题 2：呼吸间隙使用透明 margin，导致背景色穿透

**文件**: `src/themes/win98.css`, `src/themes/winxp.css`

**问题**：标题栏下方设计了一道 3px 的“呼吸间隙”，原本通过 `margin-bottom: 3px` 实现。但 margin 区域是透明的，停靠栏面板的白色背景直接透过该区域显示，在标题栏与标签行之间形成一条刺眼的白色缝隙，破坏了整体感。

```css
/* 问题代码 (win98.css) */
[data-right-dock] .win98-dock-band {
    flex: 0 0 26px;
    margin-top: 2px;
    margin-bottom: 3px;   /* 透明 margin——面板背景穿透 */
    /* ... */
}
```

**修复**：将间隙改为 `border-bottom` 绘制，并设置为各主题的表面色（win98 为 `var(--w98-surface)`，xp 为 `#ece9d8`），同时调整元素的 flex-basis 使总高度保持不变（26px → 29px，2px margin + 3px border），确保间隙颜色与主题一致。

```css
/* 修复代码 (win98.css) */
[data-right-dock] .win98-dock-band {
    flex: 0 0 29px;          /* 26 + 3px border */
    margin-top: 2px;
    margin-bottom: 0;
    border-bottom: 3px solid var(--w98-surface);
    background-clip: padding-box;
    /* ... */
}
```

### 问题 3：标题栏与标签行间的多余空隙，以及 XP 圆角实现不当

**文件**: `src/themes/win98.css`, `src/themes/winxp.css`

**问题**：
1. 在真实的 Windows 经典窗口中，菜单栏是紧贴标题栏下方的，没有任何缝隙。但现有布局在标题条下方保留了 3px 的呼吸间隙（即问题 2 中刚修复的区域），这虽然解决了颜色问题，但依然存在不符合经典窗口布局的间距。
2. XP 主题的标题栏左右上角的圆角是通过复杂的 `mask-image` 从框架层“挖出”来显示的，这种方法使得圆角边缘呈现为“方形裁剪的补丁”效果，视觉上不自然且与参考实现（XP.css）不一致。

```css
/* 问题代码：win98.css 中仍保留 border-bottom 间隙，且 divider 定位包含该间隙 */
[data-right-dock] .win98-dock-band {
    flex: 0 0 29px;        /* 含 3px border-bottom */
    border-bottom: 3px solid var(--w98-surface);
}

[data-right-dock] > .h-full.flex.flex-col::after {
    top: 31px;             /* 2px margin + 26px band + 3px gap */
}

/* 问题代码：winxp.css 中复杂的 mask 绘制圆角 */
:root[data-base46-theme='winxp'] [data-right-dock] .fixed-frame {
    -webkit-mask-image:
        linear-gradient(180deg, #000 0, #000 1px, transparent 1px, transparent 29px, #000 29px),
        linear-gradient(90deg, #000 0, #000 1px, transparent 1px, transparent calc(100% - 1px), #000 calc(100% - 1px)),
        radial-gradient(circle 14px at 0 0, #000 99%, transparent 100%),
        radial-gradient(circle 14px at 100% 0, #000 99%, transparent 100%);
    mask-composite: add;
}
```

**修复**：
1. 移除标题栏下方的 border-bottom 间隙，将标签行直接贴附在标题条下方（flex: 0 0 26px），divider 起始位置同步调整（top: 28px）。这样布局完全复刻经典窗口的紧凑关系。
2. XP 标题栏改为由条带自身携带圆角和边框（`border-radius: 8px`、`border-top`, `border-left/right`），框架遮罩只从标题栏下方开始绘制，不再参与圆角渲染，从而获得与 XP.css 参考实现完全一致的视觉效果。

```css
/* 修复代码 (win98.css)：移除间隙，紧凑贴附 */
[data-right-dock] .win98-dock-band {
    flex: 0 0 26px;
    margin-top: 2px;
    margin-bottom: 0;           /* 无 border-bottom */
    /* 不再需要 border-bottom */
}

[data-right-dock] > .h-full.flex.flex-col::after {
    top: 28px;                  /* 2px + 26px */
}

/* 修复代码 (winxp.css)：条带自行绘制圆角和边框 */
:root[data-base46-theme='winxp'] .desktop-title-bar,
:root[data-base46-theme='winxp'] .sidebar-titlebar-strip {
    margin-top: 0 !important;
    height: 29px !important;
    border-top: 1px solid #0831d9;
}
:root[data-base46-theme='winxp'] .sidebar-titlebar-strip {
    border-left: 1px solid #0831d9;
    border-top-left-radius: 8px !important;
}
/* 根据停靠栏状态分别设置右侧圆角 */
:root[data-base46-theme='winxp']:not(:has([data-right-dock])) .desktop-title-bar {
    border-right: 1px solid #001ea0;
    border-top-right-radius: 8px !important;
}
:root[data-base46-theme='winxp'] [data-right-dock] .win98-dock-band {
    border-top: 1px solid #0831d9;
    border-right: 1px solid #001ea0;
    border-top-right-radius: 8px !important;
    flex: 0 0 29px;
    margin-top: 0;
}
/* 框架遮罩简化：仅从标题栏下方开始绘制，标题栏区域透明 */
:root[data-base46-theme='winxp'] [data-right-dock] .fixed-frame {
    -webkit-mask-image: linear-gradient(180deg, transparent 0, transparent 29px, #000 29px);
    mask-image: linear-gradient(180deg, transparent 0, transparent 29px, #000 29px);
}
```

### 问题 4：分隔线起始位置未适配不同主题的标题栏高度

**文件**: `src/themes/longhorn.css`, `src/themes/winxp.css`

**问题**：停靠栏左侧的内凹分隔线（divider overlay）在 win98.css 中的 `top` 值固定为 28px（对应 win98 的 2px margin + 26px 标题栏）。WinXP 的标题栏高度为 29px（无 margin-top），Longhorn 的标题栏总高度为 30px（2px margin + 28px band）。共用该值时，WinXP 下 1px、Longhorn 下 2px 分隔线会错误地侵入标题栏区域，在视觉上形成一条穿透标题栏的竖线。

```css
/* 问题代码 (win98.css 公共规则) */
:root:is([data-base46-theme='win98'], [data-base46-theme='winxp'], [data-base46-theme='longhorn']) [data-right-dock] > .h-full.flex.flex-col::after {
    top: 28px;   /* 对 XP (29px) 和 Longhorn (30px) 不适用 */
}
```

**修复**：在每个主题的 CSS 文件中，为各自的停靠栏分隔线单独覆盖 `top` 值，使分隔线精确起始于对应标题栏底边。

```css
/* 修复代码 (winxp.css) */
:root[data-base46-theme='winxp'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 29px;
}

/* 修复代码 (longhorn.css) */
:root[data-base46-theme='longhorn'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 30px;
}
```

### 问题 5：CSS 规则插入锚点错误，导致原有规则被破坏

**文件**: `src/themes/winxp.css`

**问题**：在 commit `e9d306d3` 中，为 winxp.css 添加分隔线 `top: 29px` 规则时，选用的插入锚点 `'[data-right-dock] .win98-dock-band {'` 恰好出现在标题栏渐变背景的复合选择器列表**内部**，导致将该复合选择器的声明块切割成两部分，分隔线规则被嵌入其间。这破坏了标题栏的 Luna 渐变背景样式，使整个主题标题栏区域失去应有的蓝色渐变，呈现为“主题完全崩坏”的视觉效果。

```css
/* 插入后错误的结构（示意） */
:root[data-base46-theme='winxp'] .desktop-title-bar,
:root[data-base46-theme='winxp'] .sidebar-titlebar-strip,
/* 此处被错误插入 */
:root[data-base46-theme='winxp'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 29px;
}
/* 原始声明的后半部分被隔离，失去渐变 */
:root[data-base46-theme='winxp'] [data-right-dock] .win98-dock-band {
    background-image: linear-gradient(...);
    /* ... */
}
```

**修复**：将分隔线规则移到 `.win98-dock-band` 规则**之后**，作为独立的新规则块，确保不破坏任何已有选择器。标题栏组合规则恢复连续完整。

```css
/* 修复后的正确结构 */
:root[data-base46-theme='winxp'] .desktop-title-bar,
:root[data-base46-theme='winxp'] .sidebar-titlebar-strip,
:root[data-base46-theme='winxp'] [data-right-dock] .win98-dock-band {
    background-image: linear-gradient(...);
    /* ... */
}

/* 分隔线规则独立放置 */
:root[data-base46-theme='winxp'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 29px;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2e67aa4f` | 使 WinXP 停靠栏标题条与左侧标题网格对齐 (28px @ 1px) |
| `dbaa21e3` | 将透明呼吸间隙改为表面色实色 border-bottom，消除白色穿透缝 |
| `31016f20` | 移除标题栏与标签行间的多余间隙，实现紧凑贴附；XP 圆角和边框改为标题条自身绘制，框架遮罩简化 |
| `e9d306d3` | 为 WinXP 和 Longhorn 分别设置分隔线 top 值，适配各自标题栏高度 |
| `2b1d2ead` | 修复上一个 commit 引入的 CSS 规则剪切错误，恢复 XP 标题栏渐变 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉瑕疵** | 低 | 标题栏高度偏移、异常白色或彩色缝隙，破坏复古主题还原度 |
| **美观损失** | 低 | XP 标题栏圆角呈现为不自然的方形补丁，影响整体精致感 |
| **界面混乱（短暂）** | 中 | 在 20:56～21:02 约 6 分钟内，WinXP 主题标题栏渐变完全丢失，主题外观严重损坏 |
| **功能影响** | 无 | 所有功能正常，仅涉及外观渲染 |

## 经验教训

### 1. 共享样式必须明确主题特定尺寸的覆盖点

多主题架构中，许多基础样式定义在 win98.css 中并被后续主题继承。当某个主题需要对几何尺寸（高度、外边距）进行调整时，如果遗漏特定主题覆盖，就会产生错位。应建立“每个主题独立声明自己的关键几何尺寸”的规范，减少隐式继承带来的意外。

**行动项**：梳理所有主题间存在尺寸差异的组件，为每个主题显式声明独立的尺寸变量或覆盖规则，避免依赖跨文件继承。

### 2. CSS 间隙区域必须使用不透明绘制，避免透明 margin 导致下层穿透

布局中为营造视觉间距使用 `margin` 很常见，但若该间隙下方有其他面板背景，透明 margin 会让下层颜色直接暴露。此类间隙应改用 `border`、`box-shadow` 或伪元素背景等不透明方式绘制，并合理调整盒模型尺寸。

**行动项**：全局审查所有主题中的 `margin` 间距，识别潜在下层穿透风险，替换为安全的绘制方式。

### 3. 视觉控件的圆角和边框应由自身承载，而非依赖父层遮罩

XP 主题原先通过框架 `mask-image` 裁剪出标题栏的圆角，导致圆角区域边缘生硬且维护复杂。将圆角与边框放在标题条自身（`border-radius`、`border`）上，可以极大简化样式逻辑，并保证与参考实现的一致性。

**行动项**：将其他依赖父遮罩实现的视觉细节逐步迁移至组件自身样式，降低耦合度。

### 4. 自动化 CSS 修改须严防选择器插入破坏

在已有的复杂样式表中插入新规则时，单纯通过文本匹配的插入锚点极易匹配到复合选择器内部，造成规则拆分。应采用更安全的编辑策略（如追加到文件末尾、使用 CSS 缩进感知的 AST 工具），避免此类破坏。

**行动项**：引入 CSS 代码生成或转换流程的检查机制，在提交前自动检测选择器完整性，或改为使用 PostCSS 等结构化工具插入规则。

## 预防措施

### 短期
- [ ] 为所有主题添加停靠栏打开/关闭状态下标题栏区域的可视化回归测试截屏
- [ ] 人工审查主题 CSS 中所有基于文本锚点的插入脚本，确认无类似破坏风险
- [ ] 在 XP 主题关键视觉处增加提交前人工复查环节

### 长期
- [ ] 将主题关键几何参数（标题栏高度、间隙、分隔线位置）抽象为 CSS 自定义属性，实现一处修改、全局适配
- [ ] 使用 PostCSS 或 stylelint 插件检测选择器块完整性，防止规则被意外截断
- [ ] 建立主题组件独立的视觉测试套件，覆盖不同停靠栏状态和多主题组合

## 相关文档
- `src/themes/win98.css` - Win98 基础主题样式，定义公共 dock band 及 divider 布局
- `src/themes/winxp.css` - WinXP 主题样式，覆盖标题栏尺寸、圆角、渐变及分隔线定位
- `src/themes/longhorn.css` - Longhorn 主题样式，覆盖分隔线定位