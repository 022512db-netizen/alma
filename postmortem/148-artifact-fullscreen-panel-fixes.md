# Postmortem: 构件面板全屏模式布局与交互修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-148 |
| **严重级别** | P1 - 高 (全屏模式下构件面板布局错乱、交互失效) |
| **影响范围** | 所有在全屏模式下查看构件（代码、SVG、Mermaid 图表）的用户，尤其是 macOS 用户 |
| **发生时间** | 2026-07-11 01:58 ~ 2026-07-11 02:25 (UTC+8) |
| **持续时间** | 约 27 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

用户在构件面板中进入全屏模式时，遇到了一系列严重的布局与交互问题：

1. **浮动工作区启动器重叠**：固定在视口右侧的浮动图标栏（包含文件、终端、预览等入口）未感知构件面板的存在，直接覆盖在面板的缩放控件之上，导致用户无法点击这些控件。
2. **Mermaid 图表缩放/拖拽完全失效**：构件面板内的 Mermaid 图表（流程图、时序图等）无法响应鼠标滚轮缩放和拖拽平移，无论在全屏或非全屏状态下均无法进行交互。
3. **macOS 全屏标题被交通灯遮挡**：在 macOS 下，全屏面板的标题文字被系统原生的红绿灯按钮（关闭、最小化、最大化）遮挡，用户无法看到构件标题。
4. **全屏面板未能覆盖应用 Chrome**：全屏面板本应铺满整个窗口并遮挡所有其他 UI 元素，但由于 CSS 堆叠上下文限制，侧边栏、搜索栏、编写按钮等应用 Chrome 元素仍然穿透并绘制在面板之上。
5. **自定义交通灯控件消失**：应用在 macOS 下使用 DOM 自定义绘制的交通灯控件，因全屏面板的 Portal 层级覆盖而消失，导致用户在全屏模式下无法操作窗口控制。

这些问题相互交织，严重破坏了全屏模式的用户体验，使得该功能几乎不可用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-11 01:58 | 修复浮动工作区栏覆盖构件面板的问题 | `1a3778f1` |
| 2026-07-11 02:06 | 修复 Mermaid 图表在面板中缩放/拖拽失效问题 | `aabf1c01` |
| 2026-07-11 02:12 | 初步修复 macOS 全屏标题被交通灯遮挡 (预留 padding) | `1fd33507` |
| 2026-07-11 02:17 | 使用 Portal 将全屏面板提升至 body，解决 Chrome 穿透问题 | `23fddc4f` |
| 2026-07-11 02:25 | 将自定义交通灯控件整合到全屏面板标题内，彻底解决可见性与对齐问题 | `5707a1a4` |

## 根因分析

### 问题 1: 浮动工作区栏与构件面板重叠

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：浮动图标栏（Files/Terminal/Preview 等启动器）采用 `fixed right-3` 固定在视口右侧，仅在工作区侧边栏打开时进行避让，却完全忽略了传统的构件面板（用于预览 mermaid/code/svg）。当面板以非全屏方式停靠在右侧时，该浮动栏直接覆盖在面板及其控件之上。

```typescript
// 问题代码 - 固定 right-3，只对 workspace sidebar 做判断
className={cn(
    'fixed right-3 top-14 z-40',
    ...
)}
```

**修复**：动态获取构件面板当前占用的水平宽度 `artifactPanelOccupiedWidth`，将其计入浮动栏的 `right` 偏移量，使浮动栏始终紧贴面板左侧，随面板开闭、调整大小实时跟踪。

```typescript
// 修复代码 - 动态偏移，避免覆盖
style={{
    right: artifactPanelOccupiedWidth + 12,
    pointerEvents: effectiveIsOpen ? 'none' : 'auto',
    ...
}}
```

### 问题 2: Mermaid 缩放/拖拽完全失效

**文件**: `src/hooks/useZoomPan.ts`, `src/components/artifacts/renderers/MermaidRenderer.tsx`

**问题**：`useZoomPan` hook 在 `useEffect` 内部直接引用 `containerRef.current` 来绑定原生事件。但 `MermaidRenderer` 组件是先显示 loading 占位，待 SVG 渲染完成后才挂载实际视口元素。由于 ref 在初始挂载时为 `null`，事件绑定效果依赖的 `useEffect` 不会因 ref 后续变化而重新执行，导致所有监听器从未成功附着。

```typescript
// 问题代码 - mount 时 ref 为空，监听器永久丢失
const containerRef = useRef<HTMLDivElement>(null);

useEffect(() => {
    const el = containerRef.current;
    if (!el) return; // 此处 ref 仍为 null，直接返回
    // ... 绑定 wheel/mouse/touch 事件
}, []);
```

**修复**：将 `useRef` 替换为 callback ref + `useState`，确保当视口元素实际挂载时，容器状态更新，触发 `useEffect` 重新执行并正确绑定事件。同时引入 `requireModifierForWheel` 选项，使面板内裸滚轮即可缩放（不必需 Ctrl/Cmd），符合该容器拥有独立交互空间的预期。

```typescript
// 修复代码 - 使用 callback ref + state，确保在元素就绪后绑定
const [container, setContainer] = useState<HTMLDivElement | null>(null);
const containerRef = useCallback((node: HTMLDivElement | null) => setContainer(node), []);

useEffect(() => {
    const el = container;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
        if (requireModifierForWheel && !(e.ctrlKey || e.metaKey)) return;
        e.preventDefault();
        // ... 缩放逻辑
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    // ... 其他监听器
    return () => {
        el.removeEventListener('wheel', onWheel);
        // ...
    };
}, [container, clamp, step, requireModifierForWheel]);
```

### 问题 3: macOS 全屏标题被系统交通灯遮挡

**文件**: `src/components/artifacts/ArtifactPanel.tsx`

**问题**：全屏面板铺满整个窗口，其标题栏在 macOS 下直接位于系统原生的红绿灯按钮（traffic lights）下方。由于应用通过将原生交通灯定位至 `-100,-100` 并自行绘制 DOM 控件，标题栏没有预留避让空间，导致标题文字被遮挡。

```typescript
// 问题代码 - 标题直接渲染，无任何偏移
<div className="flex items-center gap-2 min-w-0 flex-1 overflow-hidden">
    <span className="text-sm font-medium truncate">{activeArtifact?.title || t('artifact.panel.title')}</span>
</div>
```

**修复**（初步方案）：检测全屏且为 macOS 时，为标题容器添加 `paddingLeft: 62`（即 74px 预留减去 header 已有的 12px px-3），使文字避开交通灯区域。该方案随后被最终方案取代。

```typescript
// 初步修复 - 预留 padding
style={isFullscreen && isMac ? { paddingLeft: 62 } : undefined}
```

### 问题 4: 全屏面板未能覆盖应用 Chrome

**文件**: `src/components/artifacts/ArtifactPanel.tsx`

**问题**：面板元素渲染在 Layout 组件内的 `relative z-10` 右侧 Dock 容器中，该容器创建了新的堆叠上下文。尽管面板自身设置了 `fixed inset-0 z-[110]`，其 z-index 完全被限制在该堆叠上下文内，低于根级别 `z-100` 的应用 Chrome 元素（侧边栏、搜索、编写按钮等），导致这些 Chrome 元素绘制在全屏面板之上。

```typescript
// 问题代码 - 在 Layout 的 z-10 容器内渲染，z-110 无法突破
return (
    <div ref={panelRef} className={cn('fixed inset-0 z-[110]', ...)}>
        ...
    </div>
);
```

**修复**：当全屏模式激活时，使用 `createPortal` 将面板内容直接传送到 `document.body`，使其 z-index 在根级堆叠上下文中生效，从而正确覆盖所有应用 Chrome。

```typescript
// 修复代码 - Portal 至 body 打破堆叠限制
const panelContent = (
    <div className={cn('fixed inset-0 z-[110]', ...)}>
        ...
    </div>
);
return isFullscreen ? createPortal(panelContent, document.body) : panelContent;
```

### 问题 5: 自定义交通灯控件消失及其对齐

**文件**: `src/components/artifacts/ArtifactPanel.tsx`

**问题**：macOS 原生交通灯被隐藏，应用使用 `<WindowControls />` 在 Layout 中绘制自定义控件（z-100）。当全屏面板通过 Portal 提升至 body 并设置 z-110 后，这些自定义控件也被面板覆盖而消失。问题 3 中的 `paddingLeft` 预留空间方案仅对系统交通灯有效，且与此时的架构不兼容。

```typescript
// 问题代码 - WindowControls 在 Layout 中被面板覆盖，且预留 padding 不再适用
// Layout.tsx 中的自定义控件被遮挡
```

**修复**：将 `<WindowControls />` 直接嵌入全屏面板的标题栏内部，与标题文字处于同一 flex 行，并添加 `pl-2` 保证与整体 20px 内边距一致。同时移除之前为系统交通灯添加的 74px 预留空间。该控件区域设置 `no-drag` 以确保可点击。

```typescript
// 修复代码 - 将交通灯控件搬到面板标题行内
<div className="flex items-center gap-2 min-w-0 flex-1 overflow-hidden">
    {isFullscreen && isMac && (
        <div className="shrink-0 pl-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
            <WindowControls />
        </div>
    )}
    <span className="text-sm font-medium truncate">{activeArtifact?.title || t('artifact.panel.title')}</span>
</div>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1a3778f1` | 修复浮动工作区栏重叠：动态向右偏移，避免覆盖构件面板控件 |
| `aabf1c01` | 修复 Mermaid 缩放/拖拽：使用 callback ref 解决异步挂载事件丢失，增加裸滚轮缩放选项 |
| `1fd33507` | 初步修复 macOS 标题遮挡：为标题预留 74px 交通灯空间 |
| `23fddc4f` | 使用 Portal 将全屏面板传送到 body，解决 Chrome 穿透问题 |
| `5707a1a4` | 将自定义交通灯控件整合到全屏标题行，彻底解决可见性与对齐 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作阻断** | 高 | 浮动工作区栏重叠导致缩放控件无法点击 |
| **交互失效** | 高 | Mermaid 图表的滚轮缩放与拖拽平移完全失效 |
| **信息遮蔽** | 中 | macOS 下全屏面板标题被交通灯遮挡，无法识别当前构件 |
| **视觉穿透** | 高 | 侧边栏、搜索等 Chrome 元素穿透过全屏面板，破坏沉浸体验 |
| **窗口控制丢失** | 中 | 自定义交通灯控件消失，用户无法关闭或最小化窗口 |

## 经验教训

### 1. 堆叠上下文是 z-index 的隐形边界

当组件位于 `relative`、`opacity < 1`、`transform` 等属性创建的容器内时，其子元素的 z-index 将被限制在该容器内部，无法突破到上层。全屏覆盖型组件必须脱离此类容器，通过 Portal 渲染至 body 或使用 React Context 传递坐标，确保层级独立。

**行动项**: 对所有 `fixed` 定位的全屏/遮罩组件审查其父容器是否创建了堆叠上下文，必要处统一采用 Portal 模式。

### 2. 延迟挂载的 ref 需使用 callback ref + state 模式

React 的 `useRef` 只记录初始值，不会在 ref 变更后触发重渲染。当目标元素因异步加载、条件渲染等延迟挂载时，依赖该 ref 的 `useEffect` 可能错过绑定时机。应使用 callback ref 将 DOM 节点存入 state，从而在节点可用时重新执行副作用。

**行动项**: 在项目中推广 callback ref + state 模式处理异步挂载场景，编写自定义 hook 抽象（如本次的 `useZoomPan`）。

### 3. 平台特定 UI 需考虑所有交互模式

macOS 的交通灯区域是 Electron 应用常见的布局挑战。自定义绘制控件后，需考虑 Portal 全屏面板可能将其覆盖的情况。将控件嵌入到覆盖层内部是更健壮的方案，而非依赖层级回避。

**行动项**: 建立 macOS 窗口控件与全屏/Panel 组件的集成测试，确保任何新功能不会破坏控件可见性和点击性。

### 4. 浮动 UI 元素应响应动态布局变更

固定在视口的浮动元素不能仅依赖初始布局参数，必须订阅相邻面板、侧边栏等动态区域的尺寸变化，实时调整自身偏移。

**行动项**: 抽离“视口右侧浮动元素自适应”逻辑为通用 Hook，新浮动组件强制接入，避免再次出现重叠。

## 预防措施

### 短期

- [ ] 编写 E2E 测试覆盖构件面板全屏模式：打开面板 → 进入全屏 → 验证层级覆盖、控件可见、Mermaid 缩放拖拽、浮动栏不重叠。
- [ ] 审查所有使用 `fixed` 定位的组件，确保其渲染位置（Portal 或父容器）不会导致堆叠上下文限制。
- [ ] 为 `useZoomPan` 添加单元测试，覆盖 ref 延迟挂载和事件绑定场景。

### 长期

- [ ] 建立统一的“全屏 Portal 组件”抽象，封装层级、macOS 交通灯、拖拽区域配置，使后续全屏功能直接复用。
- [ ] 将 `artifactPanelOccupiedWidth` 等动态布局变量纳入全局 Layout Context，方便所有浮动元素订阅，避免硬编码偏移。
- [ ] 在 ESLint 规则中检测 `useRef` 用于事件绑定的模式，提示改用 callback ref 或自定义 Hook。

## 相关文档

- `src/components/artifacts/ArtifactSidebar.tsx` - 浮动工作区栏自适应偏移修复
- `src/hooks/useZoomPan.ts` - 可复用缩放拖拽 Hook，支持延迟挂载与裸滚轮缩放
- `src/components/artifacts/renderers/MermaidRenderer.tsx` - Mermaid 图表渲染器，集成 useZoomPan
- `src/components/artifacts/ArtifactPanel.tsx` - 构件面板主体，Portal 与交通灯整合
- `src/components/WindowControls.tsx` - 自定义 macOS 交通灯控件