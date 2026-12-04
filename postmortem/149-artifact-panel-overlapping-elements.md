# Postmortem: Artifact 面板导致顶部区域与按钮重叠

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-149 |
| **严重级别** | P2 - 一般 (用户体验问题) |
| **影响范围** | 所有在 Artifact 面板打开时查看聊天页面的用户 |
| **发生时间** | 2026-07-11 16:08 ~ 2026-07-11 18:43 |
| **持续时间** | 约 2.5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

当用户通过点击聊天消息中的 Mermaid 图表、代码块等展开 **Artifact 内联预览面板**（右侧停靠面板）时，聊天顶部区域的多个关键 UI 元素发生位置冲撞与视觉重叠：

1. **“输出与来源”按钮与面板头部控件重叠**：该浮动按钮原本仅根据工作区侧边栏的位置进行躲避，当 Artifact 面板打开时它直接覆盖在面板头部的复制、下载等按钮上方，导致两者均不可用。
2. **标题栏面包屑被挤压/重叠**：面板缺少最大宽度约束，允许其不断扩张并挤垮聊天区域，直到聊天区域宽度不足以容纳居中的面包屑，面包屑最终与“输出与来源”按钮或浮动图标栏交叠。
3. **浮动图标栏定位偏移**：Artifact 侧边栏中的浮动图标栏使用面板的“期望宽度”（context width）进行定位，但在窄窗口或弹性布局下，面板的实际渲染宽度小于期望宽度，导致图标栏被错误地放置在主侧边栏上方而非面板边缘。

这些重叠直接破坏了顶部控制区的可访问性，用户无法正常点击按钮，面包屑也失去指引作用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-11 16:08 | 修复 ThreadResourcesButton 忽略 Artifact 面板导致按钮与面板头部重叠 | `9d80aff7` |
| 2026-07-11 18:43 | 修复多个由面板挤压导致的顶部元素堆叠（面板宽度、按钮躲避、浮动栏定位） | `9979857e` |

## 根因分析

### 核心问题：右侧停靠面板体系仅考虑工作区侧边栏的单一面板场景

整个顶部区域的布局逻辑（按钮躲避、浮动元素定位、面板尺寸约束）在设计时只假设了**工作区 Artifact 侧边栏**这一种右侧停靠面板。当新的 **Artifact 内联预览面板**加入后，系统未能将其纳入统一的 `[data-right-dock]` 体系并正确更新所有相关计算，导致两类面板同时或单独存在时，多个 UI 元素位置失控。

### 问题 1: “输出与来源”按钮只躲避工作区侧边栏，忽略 Artifact 面板

**文件**: `src/components/ThreadResources/ThreadResourcesButton.tsx`

**问题**：按钮的`right`属性完全依赖于工作区侧边栏的状态与宽度，当 Artifact 面板打开时它仍然按“无侧边栏”的逻辑定位到窗口右上角，从而与面板头部的按钮（复制、下载等）重叠。

```typescript
// 问题代码 (9d80aff7 修改前)
if (total === 0) return null;

// 只检查 sidebarOpen (工作区侧栏)
const sidebarOpen = ws.isOpen && !!ws.workspaceId;
// … 
const rightPx = !sidebarOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? 62 : ws.width + 8;
```

**修复**：引入 `ArtifactPanelContext` 以感知面板的打开状态，并同时考虑两种面板中较宽的那一个。同时通过添加共享的 `data-right-dock` 属性，统一测量实际处于右侧的停靠面板的位置。

```typescript
// 修复代码 (9d80aff7 新增)
const panel = useContext(ArtifactPanelContext);
const panelOpen = !!panel?.isOpen && (panel?.artifacts.length ?? 0) > 0;
const dockOpen = sidebarOpen || panelOpen;
// 测量实际的右侧停靠面板的左边缘
const contextDockWidth = Math.max(sidebarOpen ? ws.width : 0, panelOpen ? (panel?.width ?? 0) : 0);
const [measuredDockLeft, setMeasuredDockLeft] = useState<number | null>(null);
useLayoutEffect(() => {
  // 查询 [data-right-dock] 获取真实左边缘
  // ...
}, [dockOpen, contextDockWidth, ...]);
const rightPx = !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? 62 : dockWidth + 8;
```

同时为 `ArtifactPanel.tsx` 和 `ArtifactSidebar.tsx` 的根元素添加了 `data-right-dock` 标记，使其能被统一测量。

### 问题 2: Artifact 面板缺少最大宽度约束，挤压聊天区域

**文件**: `src/components/artifacts/ArtifactPanel.tsx`

**问题**：面板只设置了固定或用户拖拽的宽度，没有上限。当窗口较窄或用户拖宽面板时，它可以无限压缩左侧的聊天区域，导致聊条内的标题栏面包屑、浮动图标栏和“输出与来源”按钮失去生存空间，最终发生重叠。

```typescript
// 问题代码 (9979857e 修改前)
style={{ width: isFullscreen ? '100%' : width }}
```

**修复**：使用 `maxWidth` 约束，保证聊天区域永远不会小于 ~280px（标题栏等控件的最小生存空间）。计算时还考虑了主侧边栏的宽度，公式为 `max(320px, 100vw - (主侧边栏宽度) - 280px)`。用户在需要全屏预览时仍可使用全屏按钮规避此限制。

```typescript
// 修复代码 (9979857e)
import { useSidebarContext } from '@/contexts/useSidebarContext';
const { collapsed: mainSidebarCollapsed, width: mainSidebarWidth } = useSidebarContext();
// ...
style={{
    width: isFullscreen ? '100%' : width,
    maxWidth: isFullscreen ? undefined : `max(320px, calc(100vw - ${(mainSidebarCollapsed ? 0 : mainSidebarWidth) + 280}px))`,
}}
```

### 问题 3: 浮动图标栏使用面板的期望宽度定位，与实际渲染宽度不符

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：位于 Artifact 侧边栏中的浮动图标栏依靠 `artifactPanelOccupiedWidth`（来自 context 的面板期望宽度）来设置 `right` 样式。当面板因 `maxWidth` 限制而渲染得更窄时，这个 context 值未变，导致图标栏被定位到实际面板左侧很远的位置，可能悬浮在主侧边栏上方。

```typescript
// 问题代码 (9979857e 修改前)
right: artifactPanelOccupiedWidth + 12,
```

**修复**：通过 `useLayoutEffect` 实时测量面板的实际渲染宽度（查询 `[data-right-dock]` 元素的 `getBoundingClientRect`），并将这个测量值用于 `right` 计算。测量在面板动画结束后（350ms 延迟）及窗口大小、面板改变时重新触发，确保永远跟随面板的真实视觉边缘。

```typescript
// 修复代码 (9979857e 新增)
const [panelRenderedWidth, setPanelRenderedWidth] = useState(0);
useLayoutEffect(() => {
    const measure = () => {
        let w = 0;
        document.querySelectorAll('[data-right-dock]').forEach(el => {
            if (el === containerRef.current) return;
            const r = el.getBoundingClientRect();
            if (r.width > 40) w = Math.max(w, r.width);
        });
        setPanelRenderedWidth(w);
    };
    measure();
    const settle = setTimeout(measure, 350);
    return () => clearTimeout(settle);
}, [artifactPanelOccupiedWidth, windowWidth]);
// ...
right: panelRenderedWidth + 12,
```

### 问题 4: “输出与来源”按钮躲避决策仅用硬编码 62px，不适应面板头部的多按钮布局

**文件**: `src/components/ThreadResources/ThreadResourcesButton.tsx`

**问题**：当按钮无法放在面板左侧空隙时，它会“躲进”面板头部区域的右侧。旧的躲避位置用一个固定值 `62px` 计算，该值仅适合工作区侧边栏头部仅有关闭按钮（`×`）的情况。Artifact 面板头部有复制、下载等约 5 个按钮，`62px` 会直接将按钮放在这些按钮上，造成二次重叠。

```typescript
// 问题代码 (9979857e 修改前)
const dodgeIntoHeader = dockOpen && dockLeftEdge - chromeRightEdge < BUTTON_SLOT;
const rightPx = !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? 62 : dockWidth + 8;
```

**修复**：不再使用固定值，而是实时测量停靠面板头部区域最左侧按钮的坐标（`dockHeaderLeft`），将躲避位置精确设置为该按钮左侧的空白区域。同时，新的躲避逻辑还考虑了标题栏面包屑的位置（通过新增的 `data-thread-breadcrumb` 标记），避免面包屑与按钮碰撞时仅靠测量边缘无法处理的情况。

```typescript
// 修复代码 (9979857e)
const [strip, setStrip] = useState<{ dockLeft: number | null; dockHeaderLeft: number | null; crumbLeft: number | null; crumbRight: number | null }>({ ... });
useLayoutEffect(() => {
    // 测量 dockHeaderLeft: 面板头部行（top < 48px）内所有按钮的最左坐标
    // 测量 crumbLeft/crumbRight: 标题栏面包屑的实际区域
    // ...
}, [dockOpen, contextDockWidth, ...]);
const dodgeRight = strip.dockHeaderLeft !== null ? windowWidth - strip.dockHeaderLeft : 62;
const rightPx = !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? dodgeRight : normalRight;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9d80aff7` | 让“输出与来源”按钮同时感知 Artifact 面板和工作区侧边栏，并使用共享 `data-right-dock` 测量实际面板位置 |
| `9979857e` | 修复面板挤压、按钮躲避逻辑、浮动图标栏定位三大问题，彻底消除顶部元素堆叠 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能遮挡** | 中 | “输出与来源”按钮覆盖面板头部控件，导致两者都无法点击 |
| **信息遮挡** | 中 | 标题栏面包屑被挤压或与按钮重叠，线程信息不可见 |
| **界面错乱** | 低 | 浮动图标栏停靠在错误位置，视觉体验差 |
| **可发现性降低** | 低 | 面板挤压聊天区域后，部分浮动控件可能完全不可见 |

## 经验教训

### 1. 新增右侧面板必须纳入统一的停靠管理体系

系统中存在两种右侧停靠面板（工作区侧边栏、Artifact 内联面板），但它们的布局协调是通过`data-right-dock`属性和集中式测量来完成的。任何新增的右侧面板都必须立即添加该属性，并更新所有依赖测量的组件逻辑。初始 Artifact 面板的实现忽略了这一点，直接导致顶部布局崩溃。

**行动项**: 在组件和样式规范中明确：所有占用窗口右侧空间的停靠面板必须标记 `data-right-dock`，并在新增此类面板的 checklist 中包含对 `ThreadResourcesButton`、`ArtifactSidebar` 等相关组件的回归测试。

### 2. 切勿对动态区域的排版间距使用硬编码常量

面板头部的按钮数量随功能增长而变化（目前五个以上），躲避距离若使用 `62px` 这类常数，必然在面板变更时失效。正确模式是测量目标区域内元素的实时边界。

**行动项**: 对涉及动态布局的 `px` 常量进行审查，将其替换为基于 DOM 测量的实时计算。将此要求纳入 Code Review 检查项。

### 3. 尺寸约束是弹性布局的必要防线

未限制的最大宽度让面板可以压扁其兄弟区域，破坏整个页面的基本可用性。`maxWidth` 或 `minWidth` 是保护内容区域的最后一层栅栏，必须为可拖拽/可扩展的面板设置合理的边界。

**行动项**: 审查所有可调整尺寸的面板（侧边栏、底部面板等），确保它们都有基于内容最低可用宽度的 `min-width` / `max-width` 限制，并添加在窗口缩小时的行为集成测试。

## 预防措施

### 短期

- [ ] 为所有右侧停靠面板添加 `data-right-dock` 属性的 ESLint 规则或测试
- [ ] 对 `ThreadResourcesButton` 和浮动图标栏在不同面板组合、不同窗口尺寸下的表现增加可视化回归测试
- [ ] 在面板相关的 Storybook 故事中补充面板挤压和双面板同时打开的场景

### 长期

- [ ] 将顶部区域躲避逻辑抽象为一个通用的 “TopStripCollisionDetector” 组件或 Hook，统一处理所有浮动元素与停靠面板的碰撞，消灭分散的测量代码
- [ ] 浏览器窗口缩小时，自动收紧聊天区域的最小宽度，必要时将浮动控件折叠进菜单，而非让它们重叠
- [ ] 建立面板生命周期管理规范：任何新增的面板必须在注册时声明其影响的 layout 区域，系统自动收集并更新相关定位

## 相关文档

- `src/components/ThreadResources/ThreadResourcesButton.tsx` - “输出与来源”按钮的定位与躲避逻辑
- `src/components/artifacts/ArtifactPanel.tsx` - Artifact 内联预览面板、宽度约束与 `data-right-dock` 标记
- `src/components/artifacts/ArtifactSidebar.tsx` - Artifact 侧边栏、浮动图标栏的渲染宽度测量
- `src/components/TitleBar.tsx` - 标题栏面包屑添加 `data-thread-breadcrumb` 标记供测量使用