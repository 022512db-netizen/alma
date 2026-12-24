# Postmortem: Win98 主题面包屑定位修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-167 |
| **严重级别** | P2 - 一般 (视觉与布局缺陷) |
| **影响范围** | 所有使用 Win98 主题的桌面端用户；涉及标题栏面包屑、资源按钮、侧边栏折叠态 |
| **发生时间** | 2026-07-27 (主题上线) ~ 2026-07-28 02:15 |
| **持续时间** | 约 1 天 |
| **修复 Commits** | 4 个 |

## 事故描述

Win98 主题为用户呈现了一个横跨整个窗口的复古风格深蓝色标题栏，但应用在该主题下的面包屑导航、线程标题、资源按钮等多个元素出现了一系列定位与显示异常：

1. **面包屑不居中**：面包屑原本在聊天窗格内居中，当右侧 Artifact 面板展开时，面包屑明显偏离窗口物理中心，与全宽的深蓝色标题栏形成视觉割裂。
2. **长名称被截断**：面包屑容器继承了窗格时代的固定宽度限制（240px/80px），导致工作区名称在宽敞的全窗口标题栏中仍然被截断，浪费空间。
3. **面包屑被 Dock 覆盖**：深蓝色标题栏覆盖了整个窗口顶部（包括左侧聊天区和右侧 Dock），但面包屑位于聊天列栈上下文中，导致其被右侧 Dock 标题栏的蓝色背景遮挡，产生“缺失”的 illusion。
4. **资源按钮位置漂移**：资源按钮原有为 Dock 打开的避让逻辑，但在 Win98 全宽标题栏下，该逻辑使其悬停在窗口中部，未始终吸附在最小化/最大化/关闭按钮群左侧。
5. **侧边栏折叠后文字重叠**：侧边栏折叠时，标题栏内会居中显示线程标题（或应用名），而面包屑也固定在标题栏中央，导致两者叠压，完全不可读。
6. **垂直不准**：面包屑固定后的垂直位置经测量偏高约 2px，未落在深蓝色条带的几何中心。

这是一个**主题视觉一致性问题**，虽未涉及数据安全，但影响了以复古体验为核心卖点的 Win98 主题的完整性与用户信任。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-28 02:04:50 | 将面包屑固定在视口水平中线，实现窗口居中 | `d498f547` |
| 2026-07-28 02:11:10 | 解除面包屑宽度限制、门户到 body 避免遮挡、修正资源按钮定位 | `5e80bb73` |
| 2026-07-28 02:12:37 | 微调面包屑垂直位置至视觉中心 (6px → 8px) | `46106df7` |
| 2026-07-28 02:15:57 | 隐藏侧边栏折叠时与面包屑重叠的居中标题及应用名 | `06fe81c9` |

## 根因分析

### 核心问题：窗格时代布局假设在窗口级标题栏下失效

Win98 主题的深蓝色标题栏横跨整个窗口，但面包屑、资源按钮等组件仍基于“聊天窗格内存在独立标题区域”的假设进行定位和尺寸限制。当这些元素被应用到全宽主题中时，原有约束（窗格内居中、窗格宽度上限、窗格 z-index 堆叠）全部表现出错位、截断或叠压。

### 具体问题分解

#### 问题 1: 面包屑水平定位受限于窗格，非窗口居中

**文件**: `src/themes/win98.css`

**问题**：面包屑使用 `mx-auto` 在聊天窗格内弹性居中，当右侧 Artifact 面板打开时，窗格缩小、面包屑向左偏移，不再是窗口的视觉中心。

**修复**：添加固定定位，让面包屑相对于视口水平居中，脱离窗格流。

```css
/* 问题：无固定定位，面包屑在窗格内居中，偏移时偏离窗口中心 */
/* （不存在对应样式） */
```

```css
/* 修复：固定定位到视口中线 */
:root[data-base46-theme='win98'] [data-thread-breadcrumb].mx-auto {
    position: fixed;
    left: 50vw;
    top: 6px;
    transform: translateX(-50%);
    z-index: 60;
}
```

---

#### 问题 2: 面包屑宽度被窗格时代的固定上限截断

**文件**: `src/themes/win98.css`

**问题**：面包屑容器在内联样式中被限制为 `max-width: 240px`，其内部工作区名称 `span` 被限制为 `max-width: 80px`。在横跨全窗口的标题栏下，有大量可用空间却强制截断，用户体验差。

**修复**：重写为 `width: max-content; max-width: 42vw`，内部 span 上限提升至 260px，充分利用空间。

```css
/* 问题：窗格风格的固定宽度（存在于内联样式或 Tailwind 类） */
/* 未显式覆盖，导致 240px 及 80px 上限生效 */
```

```css
/* 修复：按内容自适应宽度，用视口比例限制 */
:root[data-base46-theme='win98'] [data-thread-breadcrumb].mx-auto {
    width: max-content;
    max-width: 42vw;
}

:root[data-base46-theme='win98'] [data-thread-breadcrumb].mx-auto [class*='max-w-[80px]'] {
    max-width: 260px;
}
```

---

#### 问题 3: 固定面包屑被 Dock 标题栏遮挡，且丢失白色

**文件**: `src/components/TitleBar.tsx`, `src/themes/win98.css`

**问题**：聊天列与 Artifact Dock 是同级 `z-10` 堆叠上下文，Dock 绘制在后，其深蓝色标题栏会遮盖位于聊天列内部的固定定位面包屑。此外，面包屑固定后脱离原标题栏 DOM，丢失了继承的白色文字。

**修复**：在 Mac 环境下，使用 React Portal 将面包屑节点注入 `document.body`，使之脱离聊天列堆叠上下文；同时在 CSS 中重声明白色文字。

```tsx
// 问题：面包屑作为 TitleBar 组件的直接子节点渲染
const threadMeta = displayThreadInfo ? ( <ThreadMetaSummary ... /> ) : null;

// 修复：Win98 + Mac 时通过 Portal 提升到 body
const threadMetaNode = displayThreadInfo ? ( <ThreadMetaSummary ... /> ) : null;
const threadMeta = isWin98Theme && isMac && threadMetaNode
    ? createPortal(threadMetaNode, document.body)
    : threadMetaNode;
```

```css
/* 修复：Portal 后重应用标题栏白色 */
:root[data-base46-theme='win98'] [data-thread-breadcrumb].mx-auto,
:root[data-base46-theme='win98'] [data-thread-breadcrumb].mx-auto * {
    color: #ffffff;
}
```

---

#### 问题 4: 资源按钮定位逻辑未适配全宽标题栏

**文件**: `src/components/ThreadResources/ThreadResourcesButton.tsx`

**问题**：原逻辑在 Dock 打开时计算避让位置，但在 Win98 全宽标题栏下，按钮应该永远紧贴窗口右上角的最小化/最大化/关闭按钮群，而非游移。

**修复**：增加 `isWin98Theme` 优先判断，当为 Win98 主题时直接采用固定右偏移，忽略 Dock 及折中的 `dodgeIntoHeader` 路径。

```tsx
// 问题：Win98 主题也使用通用的避让逻辑，导致按钮漂移到窗口中部
const rightPx = !dockOpen ? (isMac ? (isWin98Theme ? 66 : 4) : 116) : dodgeIntoHeader ? dodgeRight : normalRight;

// 修复：Win98 单独路径，始终吸附窗口控件
const rightPx = isWin98Theme ? (isMac ? 66 : 116) : !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? dodgeRight : normalRight;
```

---

#### 问题 5: 侧边栏折叠后居中标题与面包屑重叠

**文件**: `src/themes/win98.css`

**问题**：侧边栏折叠时，标题栏会居中显示 `ThreadTitle` 和应用名后备。面包屑固定后也居于该区域，造成文本堆叠。Win98 主题的面包屑应作为标题栏的唯一居中文字。

**修复**：在 Win98 主题下隐藏这些居中显示的标题/后备元素。

```css
/* 修复：隐藏与面包屑重复的居中文本 */
:root[data-base46-theme='win98'] .desktop-title-bar [class*='max-w-[200px]'],
:root[data-base46-theme='win98'] .desktop-title-bar h1 {
    display: none;
}
```

---

#### 问题 6: 面包屑垂直位置未精确居中

**文件**: `src/themes/win98.css`

**问题**：初始固定定位的 `top: 6px` 经测量，文本墨水中心约为 y=13.3，而深蓝色条带（高度 30px，扣除上方 2px 窗口边框）的理论中位应为 15.0，存在约 2px 偏差。

**修复**：将 `top` 调整为 8px，使文本墨水中心落在 15.2，视觉上居中对齐。

```css
/* 问题：top: 6px 导致文本整体偏高约 2px */
top: 6px;

/* 修复：调整至视觉中心 */
/* 8px, not (26-18)/2+2=6: measured text-ink centroid sat ~2px above the
   navy band's center (the window-frame overlay eats the top 2px). */
top: 8px;
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始 Win98 主题实现 | 沿用聊天窗格定位假设，未重新设计全宽标题栏下的元素布局 |
| Tailwind 内联宽度限制 | 面包屑容器使用 `max-w-[240px]`、内部使用 `max-w-[80px]` 类，且无主题覆盖 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d498f547` | 将面包屑固定在视口水平中线，实现窗口居中 |
| `5e80bb73` | 解除宽度限制、Portal 到 body、修正资源按钮吸附逻辑 |
| `46106df7` | 精确调整垂直位置至视觉中心（2px 下移） |
| `06fe81c9` | 隐藏侧边栏折叠时的重叠居中标题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉错位** | 中 | 面包屑在 Artifact 打开时偏离窗口中心，与全宽标题栏风格冲突 |
| **文字截断** | 中 | 工作区长名称在充足空间下仍被截断，降低可读性 |
| **遮挡/消失假象** | 中 | 面包屑被 Dock 标题栏覆盖，用户误以为功能缺失 |
| **按钮漂移** | 低 | 资源按钮未吸附在窗口控件旁，破坏经典 Win98 布局预期 |
| **文字叠压** | 低 | 折叠侧边栏时多行文本堆叠，无法辨认 |
| **垂直不准** | 低 | 2px 偏差，感知较弱但影响精致感 |

## 经验教训

### 1. 主题化布局必须脱离原有组件假设

当某个主题改变了全局容器结构（如标题栏从窗格内变成窗口级），所有依赖原容器结构的子组件定位、尺寸和堆叠上下文都可能失效。不能仅通过“换肤”处理，需要为特定主题审阅并重写关键布局规则。

**行动项**: 建立主题实现检查清单，包含“标题栏、侧边栏、Dock 交互下的关键元素定位审查”。

### 2. 固定定位元素的堆叠上下文需提升至公共祖先

固定定位（`position: fixed`）虽然脱离正常流，但它仍受祖先的 CSS `transform`、`perspective`、`filter` 等属性创建的新堆叠上下文约束。当聊天列和 Dock 分别形成同级堆叠上下文时，固定在聊天列内的元素会被 Dock 遮挡。应优先将其提升至 `<body>` 或根布局层。

**行动项**: 推广固定元素 Portal 模式至通用布局组件，避免主题重复踩坑。

### 3. 尺寸自适应优先于固定宽度

窗格时代的 `max-w-[240px]` 类是全宽标题栏的隐性祸根。当容器变宽时，若仍沿用硬编码宽度上限，会破坏主题的沉浸感。应尽量采用 `width: max-content` + 视口比例兜底（如 `max-width: 42vw`），让内容自适应可用空间。

**行动项**: 梳理所有硬编码宽度/高度类，为主题提供可覆盖的 CSS 变量或 Tailwind 主题扩展。

### 4. 视觉微调需要数据支持

`top` 从 6px 调整至 8px 的过程依赖精确的测量（文本墨水中心计算），而非感性估计。在像素级居中的场景中，应使用开发工具获取实际渲染指标后再修正，避免反复试错。

**行动项**: 在 UI 审查流程中引入几何测量步骤，特别是针对垂直居中的场景。

## 预防措施

### 短期

- [ ] 对 Win98 主题补全 E2E 截图测试，覆盖：面包屑水平居中（Dock 开/关、侧边栏折叠）、资源按钮位置、长工作区名不截断。
- [ ] 审查其他主题中是否存在类似的窗格级定位假设（如 toast、tooltip）。
- [ ] 为固定定位元素添加 z-index 和堆叠上下文可视化调试文档。

### 长期

- [ ] 建立主题分层覆盖架构：通用布局使用 CSS 变量，主题只修改变量值，避免大量高特异性覆盖。
- [ ] 引入视觉回归测试平台（如 Percy/Chromatic），自动检测主题加载下的布局偏移与遮挡。
- [ ] 将 Portal 提升逻辑抽象为 `PortalToRoot` 工具组件，统一管理需要脱离子堆叠上下文的渲染。

## 架构建议

### 推荐的固定元素提升模式

```
TitleBar (z-10 堆叠上下文)
  ├─ Window controls (Portal → Layout root)   ← 已有
  ├─ Breadcrumb (Portal → body)                ← 新增
  └─ Thread Resources button (调整定位，不 Portal)
```

避免在可能被遮挡的容器内使用 `fixed` 定位，改用 Portal 提升至 `body` 或 Layout 根节点，确保其绘制在所有同级堆叠上下文之上。

## 相关文档

- `src/themes/win98.css` - Win98 主题样式，修复所有面包屑定位、宽度及重叠问题
- `src/components/TitleBar.tsx` - 面包屑 Portal 逻辑注入点
- `src/components/ThreadResources/ThreadResourcesButton.tsx` - 资源按钮吸附逻辑修正