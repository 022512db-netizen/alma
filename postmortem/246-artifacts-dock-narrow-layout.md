# Postmortem: 工件坞窄布局问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-246 |
| **严重级别** | P3 - 一般 (UI 布局/可用性问题) |
| **影响范围** | 在窄宽度工件坞（Artifacts Dock）中使用浏览器预览和标签导航的用户；Windows/Linux 平台因窗口控制簇预留空间更严重 |
| **发生时间** | 2026-09-16 11:27:11 ~ 2026-09-16 11:28:24 (+0800) |
| **持续时间** | 约 1 分钟（修复提交时间跨度；用户受影响窗口可能更早） |
| **修复 Commits** | 2 个 |

## 事故描述

在工件坞宽度较窄的场景下发生了两个相关但相互独立的布局缺陷，直接影响用户对工件坞的日常使用：

1. **浏览器地址栏被挤出面板**：工件预览（Preview）顶部的浏览器控制栏是固定高度的单行 Flex 布局，左侧服务器控制按钮、中间六个导航按钮、右侧聚焦模式/外链按钮全部是固定宽度，地址栏是唯一 `flex-1` 弹性项。虽然地址栏可收缩，但 `<input>` 存在固有最小宽度（intrinsic minimum width）；当工件坞变窄到一定程度，固定宽度控件先占满可用空间，地址栏被挤出面板，用户无法看到或输入地址。

2. **标签页在 Windows/Linux 上被固定高度滚动条挤变形**：工件侧栏（ArtifactSidebar）的标签条原先使用 `overflow-x-auto` 处理溢出。Windows/Linux 上，工件坞头部还要额外预留系统窗口控制簇空间，最小宽度下即使图标模式标签也放不下。此时浏览器会在固定高度标签条内渲染真实横向滚动条，导致标签被顶起，底部出现滚动条，点击区域偏移，视觉和操作都受影响。

两个缺陷均无数据丢失或安全风险，但会明显降低窄布局下的可用性，属于典型的前端响应式布局缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 11:27:11 | 修复标签页：从横向滚动改为折叠进“…”菜单 | `60ec1e29` |
| 2026-09-16 11:28:24 | 修复浏览器地址栏：窄坞下换到独立一行 | `c3592f97` |

## 根因分析

### 核心问题：窄容器布局缺乏降级策略

两个缺陷的共同根源是：工件坞的顶部控制栏和标签条都假设可用宽度足以容纳固定宽度控件，没有为窄容器设计可靠的降级路径。

### 问题 1：固定高度单行控制栏没有换行能力

**文件**: `src/components/artifacts/preview/PreviewContainer.tsx`

**问题**：浏览器控制栏是单行固定高度布局，地址栏是唯一弹性项，但 `<input>` 有固有最小宽度。窄坞下固定宽度控件先占满空间，地址栏被推出面板。原代码没有容器查询，也没有 `min-w-0` 打破 Flex 子项的最小内容宽度。

```tsx
// 问题代码
{/* Browser Chrome - Control Bar */}
<div className="flex items-center gap-2 px-2 h-9 border-b border-border bg-muted/30">
    ...
    {/* Address Bar */}
    <form onSubmit={handleAddressSubmit} className="flex-1 flex items-center">
        <div className="relative flex-1 flex items-center">
            ...
            <input
                ref={addressInputRef}
                type="text"
                value={addressBarValue}
                onChange={e => setAddressBarValue(e.target.value)}
                placeholder={i18n.t('artifactsUi.addressPlaceholder')}
                className={cn(
                    'w-full h-6 pl-7 pr-2 text-xs rounded-md',
                    'bg-muted/50 border border-transparent',
                    'focus:outline-none focus:bg-background focus:border-border',
                    'placeholder:text-muted-foreground/50',
                    'transition-colors'
                )}
            />
        </div>
    </form>
    ...
</div>
```

**修复**：将控制栏改为 `@container` 容器查询 + `flex-wrap` 布局。当地址栏所在分组容器宽度低于 `30rem` 时，该分组切换到 `basis-full`，地址栏与同组的聚焦模式、外链按钮整体换到第二行。同时为输入框和 Flex 容器添加 `min-w-0`，允许其收缩到比固有最小宽度更小。

```tsx
// 修复代码
{/* Browser Chrome - Control Bar. Below ~30rem the address bar (with
    the two page actions that belong beside it) drops onto its own
    line: in a narrow dock the fixed-width controls used to push
    it right out of the panel (user report). Wide docks keep the
    single browser-like row. */}
<div className="@container flex flex-wrap items-center gap-x-2 gap-y-1.5 px-2 py-1.5 border-b border-border bg-muted/30">
    ...
    {/* Address Bar */}
    <div className="flex min-w-0 flex-1 items-center gap-1 @max-[30rem]:basis-full">
        <form onSubmit={handleAddressSubmit} className="flex min-w-0 flex-1 items-center">
            <div className="relative flex min-w-0 flex-1 items-center">
                ...
                <input
                    ...
                    className={cn(
                        'w-full min-w-0 h-6 pl-7 pr-2 text-xs rounded-md',
                        ...
                    )}
                />
            </div>
        </form>
        ...
    </div>
</div>
```

### 问题 2：固定高度横向滚动条导致标签被顶起

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：标签条使用 `overflow-x-auto` 处理窄容器溢出。Windows/Linux 会在固定高度条内部渲染真实横向滚动条，挤压标签并造成视觉错位。此外，之前只有一套测量“完整标签宽度”的探针，用来决定是否进入紧凑图标模式；但在 Windows/Linux 最小坞宽下，即使所有标签都变成图标，仍可能放不下，系统没有进一步降级。

```tsx
// 问题代码
{/* py-2 keeps the focus outline unclipped inside the
    overflow-x scrollport (see the comment above the bar). */}
<div
    className="flex max-w-full items-center gap-0.5 overflow-x-auto py-2"
    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
>
    {tabs.map(tab => {
        const Icon = tab.icon;
        ...
        <button
            className={cn(
                'relative flex items-center gap-1.5 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap',
                compactTabs ? 'px-2' : 'px-2.5',
                isActive ? 'text-foreground bg-muted' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
            )}
            onClick={() => setActiveTab(tab.id)}
        >
            <Icon className={compactTabs ? 'size-4' : 'size-3.5'} />
            {!compactTabs && i18n.t(tab.labelKey)}
            ...
        </button>
        ...
    })}
</div>
```

**修复**：标签条不再滚动，改为 `overflow-hidden`。新增第二个紧凑测量探针，专门测量图标模式下的单标签宽度（含徽标和“…”按钮宽度），据此计算能放下的标签数量 `compactFit`；放不下的标签折叠进尾部“…”按钮的 Popover 菜单。激活标签永远不会被折叠；如果它落入折叠区，会与最后一个可见标签互换位置。

```tsx
// 修复代码
const TAB_BUTTON_CLASS =
    'relative flex items-center gap-1.5 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap';

const [compactFit, setCompactFit] = useState(Number.POSITIVE_INFINITY);

// 第二个紧凑探针：测量图标模式下每个标签（含徽标与 “…”）的真实宽度
<div
    ref={compactMeasureRef}
    aria-hidden
    className="invisible absolute left-0 top-0 flex items-center gap-0.5 whitespace-nowrap"
>
    {tabs.map(tab => (
        <span key={tab.id} className={TAB_BUTTON_CLASS + ' px-2'}>
            {renderTabBody(tab, true)}
        </span>
    ))}
    <span className={TAB_BUTTON_CLASS + ' px-2'}>
        <Ellipsis className="size-4" />
    </span>
</div>

// 实际标签条：永不滚动，溢出部分折叠
<div
    className="flex max-w-full items-center gap-0.5 overflow-hidden py-2"
    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
>
    {visibleTabs.map(tab => { ... })}
    ...
</div>
```

折叠逻辑：

```tsx
const { visibleTabs, foldedTabs } = useMemo(() => {
    if (!compactTabs || compactFit >= tabs.length) {
        return { visibleTabs: tabs, foldedTabs: [] as typeof tabs };
    }
    const visible = tabs.slice(0, compactFit);
    const folded = tabs.slice(compactFit);
    const activeIdx = folded.findIndex(t => t.id === activeTab);

    if (activeIdx >= 0 && visible.length > 0) {
        const swapped = visible[visible.length - 1];
        visible[visible.length - 1] = folded[activeIdx];
        folded[activeIdx] = swapped;
    }

    return { visibleTabs: visible, foldedTabs: folded };
}, [compactTabs, compactFit, tabs, activeTab]);
```

## 修复方案

### 1. 容器查询 + 换行：地址栏降级

将 `PreviewContainer` 的浏览器控制栏改为 `@container` 和 `flex-wrap`，并在地址栏分组上使用 `@max-[30rem]:basis-full`。窄容器中地址栏与同组操作按钮整体换行，宽容器保持单行浏览器式布局。

### 2. “测量 + 折叠”：标签条降级

将 `ArtifactSidebar` 的标签条从 `overflow-x-auto` 改为 `overflow-hidden`，通过第二套紧凑探针计算可展示标签数量，超出部分折叠进 Popover。渲染、探针、折叠菜单共用 `renderTabBody`，避免测量与绘制不一致。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 存量布局实现 | `PreviewContainer` 使用固定高度单行控制栏，未考虑窄容器 |
| 存量标签条实现 | `ArtifactSidebar` 使用 `overflow-x-auto` 处理溢出，不适用于固定高度条和 Windows/Linux 平台 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `60ec1e29` | fix(artifacts): dock tabs fold into a "…" menu instead of scrolling — 标签折叠为“…”菜单 |
| `c3592f97` | fix(artifacts): browser address bar drops to its own line in a narrow dock — 地址栏在窄坞中换到独立一行 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **地址栏不可用** | 中 | 窄坞下地址栏被固定控件挤出可视区域，用户无法查看或输入 URL |
| **标签条布局错乱** | 中 | Windows/Linux 固定高度标签条内出现真实滚动条，标签被顶起，底部出现滚动条 |
| **导航可达性下降** | 低 | 超出宽度的标签只能通过横向滚动访问，不够直观 |
| **视觉一致性差** | 低 | 窄坞下控制栏溢出和标签滚动条破坏工件坞整体视觉效果 |
| **平台差异体验** | 低 | Windows/Linux 因系统窗口控制簇预留空间问题比 macOS 更明显 |

## 经验教训

### 1. Flex 弹性项包含固有最小宽度元素时必须显式设置 `min-w-0`

地址栏 `<input>` 在 Flex 容器中不会无限收缩。默认 `min-width: auto` 会保护其固有最小宽度，导致在窄容器中溢出。对于可能参与收缩的输入框、文本节点或媒体元素，应显式添加 `min-w-0`。

**行动项**: 建立前端样式规范，要求所有 Flex 容器内的 `<input>`、`<textarea>` 和文本节点在弹性收缩场景中显式设置 `min-w-0`。

### 2. 固定高度条不应使用 `overflow-x-auto` 作为溢出降级

`overflow-x-auto` 在固定高度容器内会引入不可控的滚动条，尤其 Windows 平台滚动条占用布局空间，破坏内容对齐。固定高度导航条应优先使用“折叠/菜单”模式，而不是滚动。

**行动项**: 审查项目中所有固定高度工具条和标签条的 `overflow-x-auto`，替换为折叠菜单、换行或 Popover 溢出方案。

### 3. 测量探针必须与实际渲染完全一致

标签折叠计算依赖不可见探针测量宽度。如果探针与真实标签按钮的 padding、图标尺寸、徽标渲染不一致，计算出的可容纳数量就会错误。本修复通过共享 `renderTabBody` 和 `TAB_BUTTON_CLASS` 消除此类偏差。

**行动项**: 对任何基于测量探针的 UI 逻辑，要求探针与实际渲染共用同一渲染函数/样式常量，避免重复实现导致漂移。

## 预防措施

### 短期

- [ ] 为 `PreviewContainer` 增加容器宽度 240px / 320px / 480px / 640px 的响应式视觉回归测试。
- [ ] 为 `ArtifactSidebar` 在 Windows、Linux、macOS 三平台最小坞宽下增加截图测试。
- [ ] 审计所有固定高度条内的 `overflow-x-auto`，标记潜在横向滚动条布局问题。
- [ ] 在代码评审中增加检查：Flex 弹性项中的 `<input>` 是否缺少 `min-w-0`。

### 长期

- [ ] 抽取通用 `DockToolbar` / `TabStrip` 组件，内建容器查询、测量探针和折叠菜单能力。
- [ ] 建立响应式 UI 设计规范：固定高度导航条禁止横向滚动，窄宽度优先折叠、换行或进入 Popover。
- [ ] 在 CI 中纳入多平台（Windows/Linux/macOS）视觉回归测试，覆盖最小工件坞宽度。

## 相关文档

- `src/components/artifacts/preview/PreviewContainer.tsx` - 浏览器控制栏地址栏换行与容器查询修复
- `src/components/artifacts/ArtifactSidebar.tsx` - 标签测量、折叠逻辑与“…”Popover 菜单
- `src/locales/en.json` - 折叠菜单相关英文文案
- `src/locales/zh.json` - 折叠菜单相关中文文案
- `src/locales/ja.json` - 折叠菜单相关日文文案