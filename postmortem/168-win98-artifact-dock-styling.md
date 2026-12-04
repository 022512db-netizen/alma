# Postmortem: Win98 主题工件停靠栏样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-168 |
| **严重级别** | P2 - 中等 (视觉一致性与交互可用性问题) |
| **影响范围** | 所有启用 Win98 主题且打开右侧工件停靠栏的用户 |
| **发生时间** | 2026-07-28 01:08 ~ 2026-07-28 02:02 |
| **持续时间** | 约 54 分钟 |
| **修复 Commits** | 7 个 |

## 事故描述

在 Win98 主题下，右侧工件停靠栏（artifact dock）存在一系列视觉与交互缺陷，破坏了经典 Windows 98 界面的还原度，并影响部分基本窗口操作：

1. **标题栏断裂**：深蓝色标题栏仅绘制在主窗格上方，工件停靠栏上方缺失该区域，导致标题栏不连续，窗口控制按钮（最小化/最大化/关闭）悬停在界面中部而非窗口右上角。
2. **窗口控件定位异常**：窗口控制簇放置于标题栏子树内部，由于父级 `transform` 导致 `fixed` 定位相对变换祖先计算，控件未能固定在窗口右上角。
3. **停靠栏顶部拖动区域无法使用**：用于实现窗口拖动的深蓝色条带由 `::before` 伪元素绘制，而 `-webkit-app-region: drag` 对伪元素无效，导致用户无法通过该区域拖拽窗口。
4. **分隔线被内容面板遮挡**：停靠栏与主窗格之间的立体分割线使用内阴影实现，但被内容面板的不透明背景覆盖，仅部分区域可见。
5. **侧边栏分隔线与停靠栏不匹配**：左侧侧边栏使用较重的阴影，与停靠栏的细沟槽分隔风格不一致。
6. **标签栏样式现代化**：停靠栏的文件/变更/提交等标签使用圆角现代 Chip 样式，而非经典的 Win98 工具栏按钮。
7. **浮动工件导轨样式不当**：半透明玻璃拟态浮动工具栏不符合 Win98 凸起银灰色面板的设计语言。

这些问题影响视觉体验和部分交互可用性，但不涉及数据或安全风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-28 01:08 | 修复标题栏跨停靠栏与窗口控件固定定位 | `f246fe67` |
| 2026-07-28 01:51 | 移除切割标题栏的停靠栏左边框 | `b080bc3d` |
| 2026-07-28 01:52 | 浮动工件导轨改为凸起 Win98 工具栏 | `c8507e3a` |
| 2026-07-28 01:58 | 停靠栏分割线改为绝对定位覆盖层 | `936047db` |
| 2026-07-28 02:00 | 标签栏改为经典 Win98 工具栏按钮 | `a307ad4d` |
| 2026-07-28 02:01 | 侧边栏分隔线与停靠栏对齐 | `31d91b85` |
| 2026-07-28 02:02 | 停靠栏深蓝条改为真实元素支持拖拽 | `b9f2f316` |

## 根因分析

### 问题 1: 标题栏未延伸至停靠栏，窗口控件定位到变换祖先

**文件**: `src/components/Layout.tsx`, `src/components/TitleBar.tsx`, `src/themes/win98.css`

**问题**：标题栏仅覆盖左侧主内容区域，工件停靠栏上方无深蓝色背景，界面不连续。窗口控制按钮以 `fixed` 定位放置在标题栏内部，由于标题栏父级存在 CSS `transform`，`fixed` 变为相对变换祖先定位，导致按钮出现在窗口中部而非右上角。

```css
/* 问题代码 - 标题栏未处理停靠栏 */
/* 没有为 data-right-dock 添加标题栏延伸的样式 */

/* 窗口控件放置在标题栏内部，受 transform 影响 */
/* Layout.tsx 中未提供独立的控件宿主；
   TitleBar.tsx 中 Win98WindowControls 直接放在内部 */
```

**修复**：为停靠栏顶部通过 `::before` 伪元素生成 26px 深蓝色条带，并使用视口固定渐变实现与主标题栏无缝拼接；将窗口控制簇移至 `Layout.tsx` 根级别独立宿主，确保 `fixed` 相对于窗口定位。

```typescript
// 修复代码 - Layout.tsx 新增独立宿主
{isMac && (
    <div className="win98-controls-host">
        <Win98WindowControls />
    </div>
)}
```

```css
/* 修复代码 - win98.css 停靠栏顶部条带 */
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col::before {
    content: '';
    display: block;
    flex: 0 0 26px;
    margin-top: 2px;
    margin-bottom: 3px;
    background-image: linear-gradient(90deg, var(--w98-navy), #1084d0);
    background-attachment: fixed; /* 与标题栏渐变对齐 */
    background-size: 100vw 100%;
}
/* 窗口控件宿主固定定位 */
:root[data-base46-theme='win98'] .win98-controls-host {
    position: fixed;
    top: 2px;
    right: 6px;
    height: 26px;
    z-index: 60;
    -webkit-app-region: no-drag;
}
```

### 问题 2: 停靠栏左边框切割标题栏

**文件**: `src/themes/win98.css`

**问题**：工件停靠栏容器上存在 `border-left`，该边框纵贯整个栏高，在深蓝色标题带区域产生一条 1px 的分割线，破坏标题栏视觉完整性。

```css
/* 问题代码 - 停靠栏左侧边框穿透标题带 */
/* 原选择器存在 border-left 定义 */
```

**修复**：移除停靠栏容器的 `border-left`，改为在内容包装器上使用 `inset` 内阴影实现分割线，并让标题带 `::before` 伪元素（位于内容包装器内部子级）自然覆盖分割线顶部，形成无缝效果。

```css
/* 修复代码 */
:root[data-base46-theme='win98'] [data-right-dock] {
    border-left: none !important;
}
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col {
    box-shadow:
        inset 1px 0 var(--w98-button-shadow),
        inset 2px 0 var(--w98-button-highlight);
}
```

### 问题 3: 浮动工件导轨样式不符合 Win98 设计语言

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`, `src/themes/win98.css`

**问题**：工件导轨使用玻璃拟态样式（`bg-background/95 backdrop-blur-sm`、圆角、柔和阴影），与 Win98 凸起银灰色面板风格严重冲突。

```typescript
// 问题代码 - 导轨无主题类名
className={cn(
    'fixed top-14 z-40',
    'flex flex-col items-center px-1 py-1.5 gap-0.5',
    'bg-background/95 backdrop-blur-sm',
    'border border-border/60 rounded-xl shadow-lg'
)}
```

**修复**：为导轨添加 `artifact-rail` 类名以便主题针对性覆盖；在 Win98 主题中移除玻璃透明效果与圆角，替换为银色凸起边框和硬偏移阴影。

```typescript
// 修复代码 - 添加主题钩子类名
className={cn(
    'artifact-rail fixed top-14 z-40',
    ...
)}
```

```css
/* 修复代码 */
:root[data-base46-theme='win98'] .artifact-rail {
    background: var(--w98-surface);
    border: none;
    box-shadow:
        var(--w98-border-raised),
        4px 4px 0 rgba(0, 0, 0, 0.25);
    backdrop-filter: none;
}
```

### 问题 4: 停靠栏分割线被内容面板遮挡

**文件**: `src/themes/win98.css`

**问题**：分割线采用内容包装器的 `inset` 内阴影实现，但文件树等内部面板具有不透明背景，渲染时覆盖了阴影，使分割线在标题带下方消失。

```css
/* 问题代码 - 依赖内阴影，被内容遮挡 */
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col {
    box-shadow:
        inset 1px 0 var(--w98-button-shadow),
        inset 2px 0 var(--w98-button-highlight);
}
```

**修复**：改为绝对定位的 `::after` 伪元素覆盖层，设置 `z-index: 10` 并 `pointer-events: none`，从标题带下方开始绘制 2px 立体的 `linear-gradient` 分割线。

```css
/* 修复代码 */
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col {
    position: relative;
}
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col::after {
    content: '';
    position: absolute;
    left: 0;
    top: 31px; /* 2px margin + 26px band + 3px gap */
    bottom: 0;
    width: 2px;
    background: linear-gradient(90deg, var(--w98-button-shadow) 0 1px, var(--w98-button-highlight) 1px 2px);
    pointer-events: none;
    z-index: 10;
}
```

### 问题 5: 停靠栏标签栏保留现代 Chip 样式

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`, `src/themes/win98.css`

**问题**：标签栏（文件/变更/提交等）使用白色圆角激活态和柔和悬停效果，与 Win98 工具栏凸起/凹陷的经典交互不符。

```typescript
// 问题代码 - 按钮无 data-state，无主题类名
<button
    className={cn(
        'relative flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded-md transition-colors',
        isActive ? 'text-foreground bg-muted' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
    )}
>
```

**修复**：为标签栏容器添加 `dock-tab-bar` 类，按钮添加 `data-state` 属性标识激活态；在 Win98 主题中移除圆角与过渡，应用平面银色背景、悬停凸起、按下/激活凹陷并叠加经典 2px 棋盘格纹理。

```typescript
// 修复代码
<div className="dock-tab-bar flex items-center ...">
    <button
        data-state={isActive ? 'active' : 'inactive'}
        className="relative flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium"
    >
```

```css
:root[data-base46-theme='win98'] .dock-tab-bar {
    border-bottom: none !important;
    background: var(--w98-surface);
    box-shadow: inset 0 -1px var(--w98-button-highlight), inset 0 -2px var(--w98-button-shadow);
}
:root[data-base46-theme='win98'] .dock-tab-bar button:hover {
    box-shadow: inset -1px -1px var(--w98-button-shadow), inset 1px 1px var(--w98-button-highlight);
}
:root[data-base46-theme='win98'] .dock-tab-bar button[data-state='active'] {
    box-shadow: inset -1px -1px var(--w98-button-highlight), inset 1px 1px var(--w98-button-shadow);
    background-image: repeating-conic-gradient(var(--w98-button-highlight) 0% 25%, var(--w98-surface) 0% 50%);
    background-size: 2px 2px;
}
```

### 问题 6: 左侧侧边栏分隔线与停靠栏不一致

**文件**: `src/themes/win98.css`

**问题**：左侧边栏使用较重的 `4px` 硬阴影和内斜面，而停靠栏分隔线为干净的 `1px shadow + 1px highlight` 沟槽，两者视觉不统一。

```css
/* 问题代码 - 多重阴影导致过重效果 */
box-shadow:
    inset -2px 0 var(--w98-button-shadow),
    inset -1px 0 var(--w98-button-highlight),
    4px 0 0 rgba(0, 0, 0, 0.25);
```

**修复**：移除右侧偏移硬阴影，保留与停靠栏相同的二重内阴影组合，实现像素级对齐。

```css
/* 修复代码 */
box-shadow:
    inset -1px 0 var(--w98-button-highlight),
    inset -2px 0 var(--w98-button-shadow);
```

### 问题 7: 停靠栏顶部深蓝条无法拖拽窗口

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`, `src/themes/win98.css`

**问题**：标题带使用 `::before` 伪元素绘制，而 Chromium 引擎不支持将 `-webkit-app-region: drag` 应用于伪元素，导致此区域无法作为窗口拖拽句柄，用户只能通过标题栏其他部分拖动。

```css
/* 问题代码 - 伪元素无法接受 app-region */
:root[data-base46-theme='win98'] [data-right-dock] > .h-full.flex.flex-col::before {
    content: '';
    /* 无法设置 -webkit-app-region */
}
```

**修复**：将标题带改为真实 DOM 元素（仅 Win98 主题可见），直接设置 `WebkitAppRegion: 'drag'` 使其成为拖拽区域；同时窗口控制按钮区域显式标记 `no-drag` 保持可点击。

```typescript
// 修复代码 - 新增真实元素
<div className="win98-dock-band hidden flex-shrink-0" 
     style={{ WebkitAppRegion: 'drag' } as React.CSSProperties} />
```

```css
:root[data-base46-theme='win98'] .win98-dock-band {
    display: block;
    flex: 0 0 26px;
    margin-top: 2px;
    margin-bottom: 3px;
    background-image: linear-gradient(90deg, var(--w98-navy), #1084d0);
    background-attachment: fixed;
    background-size: 100vw 100%;
}
/* 窗口控件区域禁止拖拽 */
.win98-controls-host { -webkit-app-region: no-drag; }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f246fe67` | 标题栏跨停靠栏延伸，窗口控件固定至窗口根级 |
| `b080bc3d` | 移除停靠栏左边框，改为内阴影避免切割标题带 |
| `c8507e3a` | 浮动工件导轨改为凸起 Win98 银色面板 |
| `936047db` | 停靠栏左侧分割线改用绝对定位覆盖层防遮挡 |
| `a307ad4d` | 标签栏改为经典 98 工具栏按钮（含棋盘格纹理） |
| `31d91b85` | 左侧边栏分隔阴影与停靠栏沟槽对齐 |
| `b9f2f316` | 深蓝色拖拽条改为真实元素，支持窗口拖动区域 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉不一致** | 中 | 标题栏断裂，侧边栏与停靠栏分隔样式冲突 |
| **交互功能降级** | 低 | 停靠栏顶部区域无法拖拽窗口；窗口控件位置偏移可能误触 |
| **主题还原度** | 低 | 按钮、导轨等保留现代样式，破坏怀旧体验 |
| **可用性混淆** | 低 | 界面割裂导致用户对窗口操作范围预期不符 |

整体影响限于启用 Win98 主题并打开工件停靠栏的视觉与轻量交互层面，无数据或安全问题。

## 经验教训

### 1. 伪元素无法承载交互属性

CSS 伪元素（`::before` / `::after`）在 Chromium 中不支持 `-webkit-app-region`，因此在需要交互区域（如窗口拖拽句柄）时必须使用真实 DOM 元素。类似限制也适用于某些布局或事件属性。

**行动项**: 建立编码规范，交互敏感区域优先使用真实元素；在 UI 组件中避免依赖伪元素提供可拖拽或可点击区域。

### 2. CSS 固定定位受变换祖先的影响

`position: fixed` 默认相对于视口，但当任意父级设置了 `transform`、`perspective` 或 `filter` 等属性时，`fixed` 将重新锚定到该变换祖先，导致元素脱离窗口坐标系。在本事故中，窗口控件因所在标题栏子树存在 `transform` 而错位，必须将控件提升至无变换根节点。

**行动项**: 建立 `fixed` 使用规则文档，尤其在组件分层中明确“无变换根容器”概念，添加相关 ESLint 插件检测可能的变换祖先干扰。

### 3. 主题覆盖应保持等效分层模型

在实现主题样式时，使用覆盖层（如绝对定位的 `::after`）替代内阴影来绘制分隔线，可有效防止内容背景遮挡。这是因为内阴影位于元素背景之上、内容之下，而独立层可自由控制 z-index 确保始终可见。

**行动项**: 在主题设计评审中，要求对背景遮挡敏感的分隔线、边框等统一使用独立覆盖层实现。

### 4. 视觉回归覆盖多面板组合场景

本次多问题共存于工件停靠栏打开状态，日常开发中可能只关注主面板或停靠栏单一状态。主题修复必须验证所有面板组合（左侧边栏、右侧停靠栏、两者同时、窗口模糊状态）。

**行动项**: 在 CI 中集成应用截图对比工具，覆盖不同面板状态和主题组合，预防视觉回归。

## 预防措施

### 短期

- [ ] 为 Win98 主题添加多面板组合（左侧边栏+右侧停靠栏、仅停靠栏、模糊窗口）的手动视觉回归清单
- [ ] 添加 CSS 规范：交互区域使用真实元素，避免伪元素承载 `app-region`
- [ ] 审查 `fixed` 定位元素所在组件树的 `transform` 使用情况，记录潜在偏移风险

### 长期

- [ ] 建立基于 Chromatic/Percy 的视觉回归测试流水线，覆盖各主题及面板状态
- [ ] 抽象 Win98 主题常用视觉模式（凸起/凹陷边框、标题带等）为可复用 CSS 工具类，减少特例化代码
- [ ] 将所有窗口控件统一提升至应用布局根级别，消除 `fixed` 定位与变换的耦合风险

## 相关文档

- `src/components/Layout.tsx` - 窗口控件根级宿主
- `src/components/TitleBar.tsx` - 标题栏组件，移除内部控件定位
- `src/components/artifacts/ArtifactSidebar.tsx` - 工件侧边栏组件，添加主题钩子和真实拖拽条
- `src/themes/win98.css` - Win98 主题样式，涵盖标题带、分割线、标签栏、导轨、分隔阴影等修复