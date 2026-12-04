# Postmortem: Longhorn 主题样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-182 |
| **严重级别** | P3 - 中等 (视觉一致性问题) |
| **影响范围** | 所有启用 Longhorn 主题的用户 |
| **发生时间** | 2026-07-31 ~ 2026-07-31 |
| **持续时间** | 约 6 分钟 (修复窗口，问题可能自主题引入以来一直存在) |
| **修复 Commits** | 2 个 |

## 事故描述

Longhorn 主题在视觉还原上存在若干偏差，影响了整体的一致性和 Plex 风格体验。具体表现为：

1. **标题栏顶部缝隙**：由于继承了基础主题的 2px 顶部外边距，标题栏与侧边栏分割线之间出现了一条极细的缝隙，在 Longhorn 的渐变色背景下十分显眼，破坏了全出血 (full-bleed) 的设计意图。
2. **Dock 栏度量偏移**：右侧 Dock 栏的 band 高度使用了 28px 的旧值，而未跟随标题栏 strips 的 26px 基础网格。这导致 band 比标题栏深出 2px，在视觉上产生错位，分割线的 `top` 值也相应偏移了 2px。
3. **Plex 风格菜单控件缺失**：侧边栏切换按钮、artifact 卡片、suggestion 提示芯片等组件仍然穿着 Win98 经典的凸起/凹陷斜角样式，而不是 Longhorn 所代表的 Plex 风格（磨砂质感、蓝色光晕）。

这些问题虽然不影响功能，但严重侵蚀了主题的真实感和沉浸体验，对细节要求高的用户造成困惑。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-31 01:25 | 修复 Plex 菜单样式并将 dock band 度量回归到基础网格 | `ba5e9ba5` |
| 2026-07-31 01:31 | 修复标题栏顶部缝隙，使 band 全出血且与 strips 对齐 | `0d56fd00` |

## 根因分析

### 问题 1: 继承的 margin-top 导致标题栏顶部出现缝隙

**文件**: `src/themes/longhorn.css`

**问题**：Longhorn 主题继承了全局基础样式，其中 `.desktop-title-bar` 和 `.sidebar-titlebar-strip` 拥有 2px 的 `margin-top`。在 Win98 主题下，该缝隙因银色背景与分割线颜色相近而不易察觉；但在 Longhorn 的 Plex 渐变背景上，这一缝隙允许侧边栏分割线的顶部露出，形成了可见的“断线”，破坏了全出血设计的整体感。

```css
/* 问题代码 (继承的全局样式) */
.desktop-title-bar,
.sidebar-titlebar-strip {
    margin-top: 2px; /* 这条缝隙在 Longhorn 下十分显眼 */
}
```

**修复**：为 Longhorn 主题显式覆盖 `margin-top: 0`，并将 `height` 和 `min-height` 明确设置为 28px，确保 band 和 strips 从坐标 0 开始，形成无缝的全出血效果。同时将 Dock band 高度也调整为 28px 以保持对齐。

```css
/* 修复代码 */
:root[data-base46-theme='longhorn'] .desktop-title-bar,
:root[data-base46-theme='longhorn'] .sidebar-titlebar-strip {
    margin-top: 0 !important;
    height: 28px !important;
    min-height: 28px !important;
}

:root[data-base46-theme='longhorn'] [data-right-dock] .win98-dock-band {
    flex: 0 0 28px;
    height: 28px;
    margin-top: 0;
}
```

### 问题 2: Dock band 度量未跟随基础网格，与标题栏 strips 错位

**文件**: `src/themes/longhorn.css`

**问题**：在之前的 Plex 重构中，标题栏 strips 保持了 Win98 基础网格的度量值（2px margin + 26px 高度），即实际占据 2~28px 的区域。然而右侧 Dock 的 band 仍然使用旧的 28px 高度，同时分割线的 `top` 设置为 30px。这导致 band 比 strips 深 2px，分割线起始位置也相应下移，破坏了标题栏的统一水平基线。

```css
/* 问题代码 */
:root[data-base46-theme='longhorn'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 30px; /* 比正常位置低 2px */
}

:root[data-base46-theme='longhorn'] [data-right-dock] .win98-dock-band {
    flex: 0 0 28px; /* 对齐到旧值 */
}
```

**修复**：将 band 高度统一为 26px，分割线 `top` 下调至 28px，使 band 和 strips 的绘制矩形完全一致（均为 2~28px），恢复了视觉对齐。

```css
/* 修复代码 */
:root[data-base46-theme='longhorn'] [data-right-dock] > .h-full.flex.flex-col::after {
    top: 28px;
}

:root[data-base46-theme='longhorn'] [data-right-dock] .win98-dock-band {
    flex: 0 0 26px;
    height: 26px;
}
```

### 问题 3: Plex 风格未应用到更多菜单控件，残留 Win98 斜角样式

**文件**: `src/themes/longhorn.css`

**问题**：Longhorn 主题的设计语言是“Plex”——采用磨砂玻璃质感的渐变面和蓝色光晕，而非 Win98 经典的凸起/凹陷斜边。但侧边栏模式切换按钮（sidebar-mode-switch）、artifact 卡片（artifact-rail）和提示芯片（suggestion-chip）仍继承了 Win98 的 `box-shadow`、`border` 和背景渐变，呈现出厚重的银色斜角质感，与整体轻透的 Plex 氛围格格不入。

```css
/* 问题代码 - 继承的 Win98 按钮/卡片样式 */
.sidebar-mode-switch button {
    /* 典型的凸起斜角效果 */
    border: 2px outset #fff;
    background: #c0c0c0;
    box-shadow: ...;
}
.artifact-rail {
    /* 凹陷的卡片效果 */
    border: 2px inset #fff;
}
```

**修复**：为这些组件覆盖 Longhorn 专属样式，使用浅色磨砂渐变背景（`#f4fcfc` → `#d7e4fb`），细边框 `#9aa5c0`，并引入 `#D0E2FF` 的蓝色光晕作为按下/选中状态的视觉反馈。Artifact 卡片和提示芯片也替换为磨砂面 + 轻微投影，去除了银白色斜角，实现了一致的 Plex 语言。

```css
/* 修复代码 - 磨砂 Plex 风格 */
:root[data-base46-theme='longhorn'] .sidebar-mode-switch button {
    background: linear-gradient(180deg, #f4fcfc 20%, #d7e4fb 35%);
    color: #3a3f4a;
    border: 1px solid #9aa5c0;
    border-radius: 3px !important;
    box-shadow: none;
}

:root[data-base46-theme='longhorn'] .sidebar-mode-switch button:not(:disabled):active,
:root[data-base46-theme='longhorn'] .sidebar-mode-switch button[aria-checked='true'] {
    background: linear-gradient(180deg, #d5e0f2, #e4ecf9);
    box-shadow: inset 0 0 3px 2px #d0e2ff;
}

:root[data-base46-theme='longhorn'] .artifact-rail {
    background: #ffffff;
    border: 1px solid #c9d4ea;
    box-shadow: 2px 3px 6px rgba(60, 80, 120, 0.2);
}

:root[data-base46-theme='longhorn'] .suggestion-chip {
    background: linear-gradient(180deg, #f4fcfc 20%, #d7e4fb 35%);
    border: 1px solid #9aa5c0;
    border-radius: 3px !important;
    box-shadow: none;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ba5e9ba5` | 1) 将 Dock band 高度从 28px 回归到 26px 基础网格，修正分割线位置；2) 为侧边栏切换按钮、artifact 卡片和提示芯片应用 Plex 磨砂风格 |
| `0d56fd00` | 消除标题栏顶部 2px 继承缝隙，实现全出血设计；同时调整 band 高度至 28px 以与全出血 strips 匹配并移除 margin-top |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉瑕疵** | 中 | 标题栏顶部可见一条 2px 的背景缝隙，在渐变上刺眼 |
| **对齐偏差** | 低 | Dock band 与标题栏 strips 未对齐，视觉基线偏移 |
| **风格不一致** | 中 | 某些控件仍显示 Win98 银色斜角，破坏 Plex 沉浸感 |

## 经验教训

### 1. 主题继承样式需仔细审查，避免“不可见缝隙”

当新主题基于旧主题构建时，继承的尺寸、外边距在原有背景下可能无伤大雅，但在新视觉风格下会被放大。此案例中 2px 的 `margin-top` 在银色主题下不可见，却破坏了 Plex 渐变背景的连续性。

**行动项**: 建立主题迁移清单，对每个主题复用时涉及的 `margin`、`padding`、`border` 进行差异化审查，确保任何视觉偏移都经过意图验证。

### 2. UI 度量网格必须保持单一事实源

标题栏 strips 和 Dock band 应该共享同一个度量基准（如 2px margin + 26px 高度），但历史上分别维护了两个值。重构时如果没有统一更新，就会出现错位。

**行动项**: 为标题栏、侧边栏等复合布局定义一组 CSS 自定义属性作为网格常量，所有子组件引用这些变量，避免硬编码度量值。

### 3. 主题语言应贯穿到每一个控件

Longhorn 主题被设计为完全的 Plex 风格，但部分交互控件（开关、卡片、芯片）未及时覆盖，导致“主题只换了一半”的用户感知。

**行动项**: 在定义主题变更时，使用组件清单 (如 Storybook) 逐一检查所有交互控件的样式覆盖情况，编写冒烟测试以确保无 Win98 斜角残留。

## 预防措施

### 短期
- [ ] 对 Longhorn 主题进行完整视觉走查，列出所有仍继承 Win98 样式的组件
- [ ] 将标题栏高度、Dock band 高度等度量值抽取为 CSS 自定义属性，统一引用
- [ ] 为关键视觉区域（标题栏、Dock、侧边栏）增加截图对比测试，防止回归

### 长期
- [ ] 建立主题设计 token 系统，将颜色、间距、阴影等抽象为语义化令牌，主题仅切换令牌值
- [ ] 实现组件级主题覆盖的自动化检测，当新组件未提供 Longhorn 样式时发出警告
- [ ] 将视觉测试集成到 CI 管线，对不同主题截屏并进行差异比较

## 相关文档

- `src/themes/longhorn.css` - Longhorn 主题样式定义，本次所有修改均集中于此文件