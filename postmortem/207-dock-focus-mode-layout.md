# Postmortem: 侧边栏停靠与专注模式布局修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-207 |
| **严重级别** | P2 - 中等（用户体验与布局功能缺陷，无数据泄漏、无数据丢失） |
| **影响范围** | 所有使用右侧 Artifact 停靠面板（dock）与专注模式（focus mode）的桌面客户端用户；尤其在窄窗口、侧边栏展开/收起、手动拖拽停靠宽度、进入/退出专注模式等布局组合下触发 |
| **发生时间** | 2026-08-27 17:20 ~ 2026-08-27 21:29（+0800，首个修复提交至末个修复提交；用户报告可能早于该窗口） |
| **持续时间** | 约 4 小时 9 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故由多名用户通过截图和 DevTools 测量报告，涉及侧边栏停靠与专注模式下的多个布局缺陷，主要表现如下：

1. **手动拖拽可完全掩埋对话列**：用户向右拖拽 dock 分隔条时，对话列可以被压缩到完全不可见；而“完全覆盖内容区”本应只是专注模式的一键行为。
2. **拖拽与渲染使用两套宽度公式**：拖拽过程中存储的宽度，在不同的布局状态（特别是侧边栏收起/展开）下渲染结果不一致，可能覆盖收起侧边栏的浮动按钮，或与预期位置发生偏移。
3. **专注模式导致关闭按钮 × 被推出屏幕**：进入专注模式后，dock 渲染为全宽，但布局仍保留 10px 内容 gutter，导致整行 flex 内容超出窗口恰好 10px，dock 头部的 × 关闭按钮被推到窗口右边缘之外。
4. **专注模式遗留会话时间线**：退出专注模式前，`ConversationTimeline` 仍停留在旧的对话列位置，直接浮在主侧边栏上方。
5. **窄 dock 标签折成单字竖列**：dock 宽度较窄时，中文/日文/韩文标签被 flex 布局换行成单字竖列，标签栏无法正常使用。
6. **标签条空白区域无法拖动窗口**：整个 tab strip 都被设置为 `no-drag`，导致标签与关闭按钮之间的空白区域无法拖动桌面窗口。
7. **专注模式 dock 覆盖侧边栏右侧边缘**：10px gutter 被误当作“装饰性间距”而在 flush 状态下移除，实际它补偿的是侧边栏卡片 `m-2.5` 的右侧 10px overhang。
8. **专注模式下仍可手动拖拽 dock 分隔条**：拖拽会写入部分宽度，而专注模式的浮动 composer 仍按全宽居中，导致两者不同步。

这些缺陷虽然不会造成数据安全问题，但严重破坏了 dock/focus 模式下的核心交互与视觉一致性。

## 时间线

按提交时间排序：

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-27 17:20:19 | fix(dock): compact icon-only tabs when narrow; focus mode no longer pushes the × off-screen | `1259c82b` |
| 2026-08-27 17:38:53 | fix(dock): manual sizing always leaves a chat column; focus-mode leftovers cleaned up | `29adc3ce` |
| 2026-08-27 21:29:11 | fix(dock): focus mode respects the sidebar card's 10px overhang — no more covering the sidebar | `9a06bc95` |

## 根因分析

### 核心问题：dock 布局几何在多个代码路径中缺少单一事实源

用户可见的 dock 几何位置由多个因素共同决定：

```
窗口宽度
  − 侧边栏占用宽度（含卡片 overhang）
  − 10px content gutter
  − Artifact 面板占用宽度
  − 手动拖拽 clamp
  = dock 可用宽度
```

但在本次事故中，`Layout.tsx`、`ArtifactSidebar.tsx` 的渲染路径、`ArtifactSidebar.tsx` 的拖拽路径、`ConversationTimeline.tsx` 等多个文件对“侧边栏占用”“是否 flush”“是否全宽”“专注模式下应隐藏什么”存在不同假设。以下问题均可追溯到这一根因。

---

### 问题 1：`dockFlush` 只检查存储宽度，未纳入 focus mode 实际渲染宽度

**文件**: `src/components/Layout.tsx`

**问题**：进入 focus mode 时，`resolveDockWidth` 会忽略用户存储的 `dockWidth` 并渲染为全宽。但 `Layout` 的 `dockFlush` 判断只比较用户存储宽度，因此 focus mode 下 `dockFlush` 依旧为 `false`，10px content gutter 被保留。整行 flex 内容超出窗口 10px，dock 头部的 × 关闭按钮被推出右边缘。

```typescript
// 问题代码（1259c82b 前）
const { isOpen: dockOpen, width: dockWidth } = useArtifactWorkspaceContext();

const [layoutWinWidth, setLayoutWinWidth] = useState(() => window.innerWidth);
useEffect(() => {
    const onResize = () => setLayoutWinWidth(window.innerWidth);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
}, []);

const dockFlush = dockOpen && !sidebarCollapsed && dockWidth >= layoutWinWidth - sidebarWidth - 12;
```

```typescript
// 修复代码（1259c82b）
const { isOpen: dockOpen, width: dockWidth, isFocusMode: dockFocusMode } = useArtifactWorkspaceContext();

// Focus mode renders the dock at the FULL available width regardless of the
// user's stored dockWidth (resolveDockWidth), so the stored-width check
// alone missed it: the gutter stayed while the dock claimed the whole row,
// overflowing the window by exactly the gutter's 10px — which pushed the
// dock header's × close button off the right edge (user report).
const dockFlush = dockOpen && (dockFocusMode || (!sidebarCollapsed && dockWidth >= layoutWinWidth - sidebarWidth - 12));
```

**后续演进**：`29adc3ce` 引入 `dockManualMaxWidth` 后，手动拖拽不再可能达到 flush 状态，因此条件收敛为 `dockOpen && dockFocusMode`；`9a06bc95` 最终发现 10px 并不是装饰性 gutter，彻底删除了 `dockFlush`，让内容行永远从侧边栏卡片真实右边缘开始。

---

### 问题 2：手动拖拽宽度没有上限，且拖拽与渲染使用两套公式

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`、`src/components/artifacts/dockGeometry.ts`

**问题**：拖拽路径使用 `window.innerWidth - leftSidebarSpace - artifactPanelOccupiedWidth` 作为 available width，其中 collapsed 状态还用了一个硬编码的 `COLLAPSED_CHROME_RESERVE = 190`；渲染路径则使用另一套公式，且没有把 `dockManualMaxWidth` 传入 `resolveDockWidth`。这导致：

- 手动拖拽可以完全覆盖对话列；
- 同一存储宽度在拖拽路径和渲染路径下表现不同；
- 在 collapsed 侧边栏下，一个布局下存储的宽度在另一个布局下会覆盖 collapsed chrome。

```typescript
// 拖拽路径：问题代码（29adc3ce 前）
useEffect(() => {
    if (!isResizing) return;

    // Calculate available width considering left sidebar.
    const COLLAPSED_CHROME_RESERVE = 190;
    const leftSidebarSpace = sidebarCollapsed ? COLLAPSED_CHROME_RESERVE : mainSidebarWidth;
    const availableWidth = Math.max(0, window.innerWidth - leftSidebarSpace - artifactPanelOccupiedWidth);

    // ...
});
```

```typescript
// 渲染路径：问题代码（29adc3ce 前）
const leftSidebarSpace = sidebarCollapsed ? 0 : mainSidebarWidth;
const availableWidth = Math.max(0, windowWidth - leftSidebarSpace - artifactPanelOccupiedWidth);
const effectiveWidth = resolveDockWidth({ isFocusMode, width, availableWidth });
```

**修复**：抽出纯函数 `dockManualMaxWidth`，拖拽与渲染共享同一个 clamp。该函数保证手动 sizing 永远保留至少 360px 对话列；完全覆盖内容区的行为只属于 focus mode。

```typescript
// 拖拽路径：修复代码（29adc3ce）
useEffect(() => {
    if (!isResizing) return;

    // ONE clamp shared with the render path (dockManualMaxWidth): drag and
    // render previously used different formulas, so a width stored under
    // one layout rendered over the collapsed sidebar's chrome — or buried
    // the chat column entirely — under another.
    const availableWidth = dockManualMaxWidth({
        windowWidth: window.innerWidth,
        sidebarCollapsed,
        mainSidebarWidth,
        panelWidth: artifactPanelOccupiedWidth,
    });

    // ...
});
```

```typescript
// 渲染路径：修复代码（29adc3ce）
const effectiveWidth = resolveDockWidth({
    isFocusMode,
    width,
    availableWidth,
    manualMaxWidth: dockManualMaxWidth({
        windowWidth,
        sidebarCollapsed,
        mainSidebarWidth,
        panelWidth: artifactPanelOccupiedWidth,
    }),
});
```

`dockManualMaxWidth` 为纯函数，并由 `dockGeometry.test.ts` 覆盖测试。

---

### 问题 3：专注模式未隐藏遗留的 ConversationTimeline

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：专注模式会用全宽 preview 覆盖对话列，preview 自带浮动 composer。但 `ConversationTimeline` 仍停留在旧对话列位置，视觉上浮在主侧边栏上方，指向一个已经不可见的对话列。

```typescript
// 问题代码（29adc3ce 前）
if (turns.length === 0 || !activeTurn) {
    return null;
}
```

```typescript
// 修复代码（29adc3ce）
// Focus mode covers the whole chat column with the preview (which brings
// its own floating composer) — a timeline left floating there lands on top
// of the main SIDEBAR instead (user screenshot). Hide it for the duration.
const { isOpen: dockOpen, isFocusMode: dockFocusMode } = useArtifactWorkspaceContext();

if (turns.length === 0 || !activeTurn || (dockOpen && dockFocusMode)) {
    return null;
}
```

---

### 问题 4：窄 dock 标签无 compact 模式，CJK 标签折成单字竖列

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：标签按钮始终显示 label，且没有 `whitespace-nowrap`。当 dock 宽度不足时，中文/日文/韩文标签会在 flex 容器中换行，形成单字竖列，标签栏高度异常且难以点击。

```tsx
// 问题代码（1259c82b 前）
<div
    className="flex items-center gap-0.5 overflow-x-auto min-w-0 flex-1 py-2"
    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
>
    {tabs.map(tab => {
        const Icon = tab.icon;
        const isActive = activeTab === tab.id;
        // ...
        return (
            <button
                key={tab.id}
                className={cn(
                    'relative flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded-md transition-colors',
                    isActive ? 'text-foreground bg-muted' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                )}
                onClick={() => setActiveTab(tab.id)}
            >
                <Icon className="size-3.5" />
                {i18n.t(tab.labelKey)}
            </button>
        );
    })}
</div>
```

**修复**：新增 invisible full-label probe，用 `ResizeObserver` 测量“带标签的完整宽度”，当放不下时切换为 icon-only compact 模式，label 进入 tooltip；并加入 24px hysteresis 防止边界抖动。

```tsx
// 修复代码（1259c82b）
const tabStripRef = useRef<HTMLDivElement>(null);
const tabMeasureRef = useRef<HTMLDivElement>(null);
const [compactTabs, setCompactTabs] = useState(false);

useLayoutEffect(() => {
    if (!isContentVisible) return;
    const strip = tabStripRef.current;
    const probe = tabMeasureRef.current;
    if (!strip || !probe) return;

    const update = () => {
        const avail = strip.clientWidth;
        const need = probe.scrollWidth;
        if (avail === 0 || need === 0) return;
        setCompactTabs(prev => (prev ? avail < need + 24 : avail < need));
    };

    update();
    const observer = new ResizeObserver(update);
    observer.observe(strip);
    observer.observe(probe);
    return () => observer.disconnect();
}, [isContentVisible]);
```

```tsx
// 真实渲染
<button
    key={compactTabs ? undefined : tab.id}
    className={cn(
        'relative flex items-center gap-1.5 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap',
        compactTabs ? 'px-2' : 'px-2.5',
        isActive ? 'text-foreground bg-muted' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
    )}
    onClick={() => setActiveTab(tab.id)}
>
    <Icon className={compactTabs ? 'size-4' : 'size-3.5'} />
    {!compactTabs && i18n.t(tab.labelKey)}
</button>
```

---

### 问题 5：标签条空白区域被整体 `no-drag` 覆盖

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：整个 tab strip 被设置为 `WebkitAppRegion: 'no-drag'`。Electron 中该区域无法拖动窗口。标签与 × 之间的空白区域本应继承标题栏的 drag 能力，但因为整个 strip 都 no-drag，用户无法通过空白区域拖动窗口。

```tsx
// 问题代码（29adc3ce 前）
<div
    ref={tabStripRef}
    className="relative flex items-center gap-0.5 overflow-x-auto min-w-0 flex-1 py-2"
    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
>
    {/* probe 与 tabs 都在 no-drag 区域内 */}
</div>
```

**修复**：外层 `flex-1` 不设置 `app-region` 覆盖，继承标题栏的 drag 区域；只有内层 content-sized tab row 才显式 `no-drag`。这样空白区域可以拖动窗口，标签和关闭按钮仍可点击。

```tsx
// 修复代码（29adc3ce）
{/* Outer flex-1 carries NO app-region override, so the empty
    run between the last tab and the × inherits the bar's
    drag region. Only the inner, content-sized tab row opts out. */}
<div ref={tabStripRef} className="relative flex min-w-0 flex-1 items-center">
    {/* Invisible full-label probe */}
    <div ref={tabMeasureRef} aria-hidden className="invisible absolute left-0 top-0 flex items-center gap-0.5 whitespace-nowrap">
        {/* ... */}
    </div>

    <div
        className="flex max-w-full items-center gap-0.5 overflow-x-auto py-2"
        style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
    >
        {/* tabs */}
    </div>
</div>
```

---

### 问题 6：10px gutter 被误读为装饰性间距，focus mode 覆盖侧边栏右侧边缘

**文件**: `src/components/Layout.tsx`、`src/components/artifacts/ArtifactSidebar.tsx`

**问题**：侧边栏卡片在内部渲染时带有 `m-2.5` left margin，并且所在 layer 宽度仅为 `sidebarWidth`，因此卡片视觉右边缘实际位于 `sidebarWidth + 10`。这个 10px overhang 被 Layout 的 `+10 gutter` 补偿。

此前为了“flush”而移除 10px，实际上让内容行从卡片内部 10px 处开始，导致 focus mode 全宽 dock 覆盖侧边栏右侧 10px。用户在 DevTools 中测量到：layer 宽度 231px，卡片 `m-2.5 + width 231px`，视觉右边缘为 241px。

```tsx
// 问题代码（9a06bc95 前，Layout.tsx）
const { isOpen: dockOpen, isFocusMode: dockFocusMode } = useArtifactWorkspaceContext();

// focus mode 下 dockFlush 为 true，marginLeft 不再 +10
const dockFlush = dockOpen && dockFocusMode;

// ...
style={{
    marginLeft: isIOS || sidebarCollapsed
        ? 0
        : sidebarWidth + (isWin98Theme || dockFlush ? 0 : 10)
}}
```

```tsx
// 问题代码（9a06bc95 前，ArtifactSidebar.tsx）
const leftSidebarSpace = sidebarCollapsed ? 0 : mainSidebarWidth;
const availableWidth = Math.max(0, windowWidth - leftSidebarSpace - artifactPanelOccupiedWidth);

const isFlushMax = isFocusMode || (
    !sidebarCollapsed &&
    effectiveWidth >= windowWidth - mainSidebarWidth - artifactPanelOccupiedWidth - 12
);
```

**修复**：内容行永远从侧边栏卡片真实右边缘开始；dock 通过将自身宽度设为 full row 来实现 flush，而不是删除 10px。侧边栏占用宽度统一计为 `width + 10`（win98 方形无 margin 侧边栏除外）。

```tsx
// 修复代码（9a06bc95，Layout.tsx）
// The 10px is NOT a decorative gutter: the sidebar CARD renders m-2.5
// INSIDE a layer that is only `sidebarWidth` wide, so the card's visual
// right edge sits at sidebarWidth + 10.
// The row must AL