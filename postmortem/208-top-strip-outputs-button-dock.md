# Postmortem: 顶栏输出按钮停靠修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-208 |
| **严重级别** | P2 - 中等（UI 布局缺陷，视觉重叠与交互障碍，无数据风险） |
| **影响范围** | 所有在右侧 workspace artifact dock 打开状态下使用顶栏 Outputs & Sources 按钮的用户；以及打开/关闭浮动 artifact rail 的用户 |
| **发生时间** | 2026-08-27 16:53 ~ 2026-08-27 19:08 (+0800) |
| **持续时间** | 约 2 小时 15 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

顶栏输出按钮（`ThreadResourcesButton`）是一个浮动在 Chat 页面顶部右侧的入口按钮，用于展示 outputs/sources 数量并打开 Popover 面板。该按钮需要在右侧 workspace artifact dock 打开时避让 dock header，否则会叠加在 dock 的标签页或关闭按钮上。

在较早的实现中，按钮通过测量 dock header 顶部 48px 条带内所有按钮的左边缘位置来决定停靠点。随着 dock header 从单一的关闭按钮（×）演变为包含标签页条（Files / Changes / … / Tools）的复合结构，原测量逻辑仍然将所有按钮纳入统计，导致按钮被错误地停靠在标签页上方，例如压在 Browser 标签页上或悬浮在 header 中间，造成遮挡与误触。

与此同时，浮动 artifact rail 的隐藏仅通过 animated opacity 实现，虽然视觉上透明，但组件仍以 `z-40` 常驻在 DOM 中。当退场动画被中断或卡住时，其图标会穿透已经打开的 dock 标签条，形成 ghost 残影。

第一次提交（`d5a7160a`）将锚点限制为 dock 右缘 160px 内的按钮控制簇，并让浮动 rail 在隐藏 340ms 后真正从 DOM 卸载。但用户随后仍遇到按钮与 dock 标签重叠的问题：按钮位置由多套 DOM 测量公式驱动，focus 切换、宽度变化、header 新增元素都会让测量值过期，逐点打补丁无法根治。

第二次提交（`ea2134b2`）进行了结构性修复：dock header 新增专用 flex 插槽 `[data-dock-header-slot]`，按钮在 dock 打开时通过 portal 进入该插槽，作为真实 flex 子节点参与布局，因此无论在何种宽度、focus 状态或主题下，都不可能再覆盖标签页或关闭按钮。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-27 16:53 | 第一次修复：限制 dock header 停靠锚点为右缘 160px 控制簇；浮动 artifact rail 在隐藏 340ms 后真正卸载 | `d5a7160a` |
| 2026-08-27 19:08 | 第二次修复：dock header 提供专用 flex 插槽，输出按钮 portal 入槽；删除整套测量/避让公式 | `ea2134b2` |

## 根因分析

### 问题 1: Dock header 顶部条带锚点选择过宽，导致按钮叠上标签页

**文件**: `src/components/ThreadResources/ThreadResourcesButton.tsx`

**组件**: `ThreadResourcesButton`（diff hunk 起始约 358 行）

**问题**：当右侧 dock 打开时，按钮需要停靠到 dock header 中。原实现通过 `querySelectorAll('button')` 查找 dock 内顶部 48px 条带中的所有按钮，并取最小 `left` 作为停靠锚点。该逻辑在 dock header 只有单独关闭按钮（×）时是成立的；但随着 header 引入标签页条（Files / Changes / … / Tools），最小 `left` 对应的是第一个标签页，而不是右缘控制簇，结果按钮停靠后直接压住标签页。

```typescript
// 问题代码
el.querySelectorAll('button').forEach(b => {
    const br = b.getBoundingClientRect();
    if (br.width > 0 && br.top < 48) dockHeaderLeft = dockHeaderLeft === null ? br.left : Math.min(dockHeaderLeft, br.left);
});
```

**修复**：将统计范围限制为 dock 右缘 160px 内的按钮控制簇，只统计关闭按钮及右侧按钮组，使按钮落在最后一个标签页与关闭按钮之间的空隙。

```typescript
// 修复代码
el.querySelectorAll('button').forEach(b => {
    const br = b.getBoundingClientRect();
    if (br.width > 0 && br.top < 48 && br.right > r.right - 160) {
        dockHeaderLeft = dockHeaderLeft === null ? br.left : Math.min(dockHeaderLeft, br.left);
    }
});
```

### 问题 2: 浮动 artifact rail 仅以 opacity 动画隐藏，未从 DOM 卸载，导致 ghost 残影

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**组件**: `ArtifactSidebar`（diff hunk 起始约 137、465、534 行）

**问题**：浮动 artifact rail 在需要隐藏时，只通过动画将 `opacity` 过渡到 0，但组件始终挂载在 `z-40` 的 fixed 容器中。如果退场动画被中断或出现 wedged 状态，图标会穿透已经打开的 dock 标签条，形成 ghost 残影。另外，CSS 变量 `--floating-artifact-bar-bottom` 的发布 effect 仅在首次挂载时执行，并在 cleanup 中删除属性，逻辑与隐藏状态脱节。

```typescript
// 问题代码：仅靠 opacity 隐藏，元素仍在 DOM 中
<motion.div
    ref={floatingBarRef}
    initial="hidden"
    animate={effectiveIsOpen || railSquished ? 'hidden' : 'visible'}
    variants={{
        hidden: {
            opacity: 0,
            x: 88,
            filter: 'blur(5px)',
            transition: {
                duration: 0.3,
                ease: [0.4, 0, 1, 1],
                opacity: { duration: 0.22, ease: [0.4, 0, 1, 1] },
                filter: { duration: 0.22, ease: [0.4, 0, 1, 1] },
            },
        },
        visible: {
            opacity: 1,
            x: 0,
            filter: 'blur(0px)',
            transition: {
                duration: 0.78,
                ease: [0.22, 1, 0.36, 1],
                opacity: { duration: 0.36, ease: [0.16, 1, 0.3, 1] },
                filter: { duration: 0.52, ease: [0.16, 1, 0.3, 1] },
            },
        },
    }}
    className={cn(
        'artifact-rail fixed top-14 z-40',
        'flex flex-col items-center px-1 py-1.5 gap-0.5',
        'bg-background/95 backdrop-blur-sm',
        'border border-border/60 rounded-xl shadow-lg'
    )}
>
...
</motion.div>
```

**修复**：引入 `railHidden` 与 `railUnmounted` 状态。隐藏时启动 340ms 定时器，在动画结束后将组件真正卸载；同时 `hidden` variant 增加 `transitionEnd: { visibility: 'hidden' }` 作为硬终态，防止中途状态产生 ghost。CSS 变量发布 effect 依赖 `railUnmounted` 重新执行，并仅在侧边栏整体卸载时移除变量。

```typescript
// 修复代码：动画结束后真卸载
const railHidden = effectiveIsOpen || railSquished;
const [railUnmounted, setRailUnmounted] = useState(railHidden);
useEffect(() => {
    if (railHidden) {
        const timer = setTimeout(() => setRailUnmounted(true), 340);
        return () => clearTimeout(timer);
    }
    setRailUnmounted(false);
}, [railHidden]);

// 条件渲染，卸载后不再存在于 DOM
{!railUnmounted && (
    <motion.div
        ref={floatingBarRef}
        initial="hidden"
        animate={railHidden ? 'hidden' : 'visible'}
        variants={{
            hidden: {
                opacity: 0,
                x: 88,
                filter: 'blur(5px)',
                transitionEnd: { visibility: 'hidden' },
                transition: {
                    duration: 0.3,
                    ease: [0.4, 0, 1, 1],
                    opacity: { duration: 0.22, ease: [0.4, 0, 1, 1] },
                    filter: { duration: 0.22, ease: [0.4, 0, 1, 1] },
                },
            },
            visible: {
                visibility: 'visible',
                opacity: 1,
                x: 0,
                filter: 'blur(0px)',
                transition: {
                    duration: 0.78,
                    ease: [0.22, 1, 0.36, 1],
                    opacity: { duration: 0.36, ease: [0.16, 1, 0.3, 1] },
                    filter: { duration: 0.52, ease: [0.16, 1, 0.3, 1] },
                },
            },
        }}
        ...
    >
...
```

### 问题 3: 基于 DOM 测量的多公式停靠策略本质脆弱，测量值易过期

**文件**: `src/components/ThreadResources/ThreadResourcesButton.tsx`

**组件**: `ThreadResourcesButton`（diff hunk 起始约 1、257、299、346、426 行）

**问题**：第一次修复后，按钮仍有四套位置公式：window-right、left-of-dock、dodge-into-header、crew-dodge。这些公式依赖 `useLayoutEffect` 手动测量 `[data-right-dock]`、dock header 按钮、面包屑等几何信息。focus 切换会改变实际渲染宽度，但不会更新 `useLayoutEffect` 依赖数组中的存储宽度，导致 `strip` 测量值过期；header 每新增一个占位元素，公式又可能漂移。每次只针对某个碰撞状态打补丁，用户仍会在下一个状态遇到重叠。根因在于用命令式 post-layout 绝对定位去模拟本应由 flex 布局保证的不重叠关系。

```typescript
// 问题代码：依赖测量与多套位置公式
const sidebarOpen = ws.isOpen && !!ws.workspaceId;
const panelOpen = !!panel?.isOpen && (panel?.artifacts.length ?? 0) > 0;
const dockOpen = sidebarOpen || panelOpen;
const contextDockWidth = Math.max(sidebarOpen ? ws.width : 0, panelOpen ? (panel?.width ?? 0) : 0);
const [strip, setStrip] = useState<{
    dockLeft: number | null;
    dockHeaderLeft: number | null;
    crumbLeft: number | null;
    crumbRight: number | null;
}>({
    dockLeft: null,
    dockHeaderLeft: null,
    crumbLeft: null,
    crumbRight: null,
});

useLayoutEffect(() => {
    if (!dockOpen) {
        setStrip({ dockLeft: null, dockHeaderLeft: null, crumbLeft: null, crumbRight: null });
        return;
    }
    const measure = () => {
        let dockLeft: number | null = null;
        let dockHeaderLeft: number | null = null;
        document.querySelectorAll('[data-right-dock]').forEach(el => {
            const r = el.getBoundingClientRect();
            if (r.width <= 40) return;
            dockLeft = dockLeft === null ? r.left : Math.min(dockLeft, r.left);
            el.querySelectorAll('button').forEach(b => {
                const br = b.getBoundingClientRect();
                if (br.width > 0 && br.top < 48 && br.right > r.right - 160) {
                    dockHeaderLeft = dockHeaderLeft === null ? br.left : Math.min(dockHeaderLeft, br.left);
                }
            });
        });
        const crumb = document.querySelector('[data-thread-breadcrumb]')?.getBoundingClientRect() ?? null;
        setStrip({
            dockLeft,
            dockHeaderLeft,
            crumbLeft: crumb && crumb.width > 0 ? crumb.left : null,
            crumbRight: crumb && crumb.width > 0 ? crumb.right : null,
        });
    };
    measure();
    const settle = setTimeout(measure, 350);
    return () => clearTimeout(settle);
}, [dockOpen, contextDockWidth, windowWidth, ws.isResizing, panel?.isResizing]);

const dockLeftEdge = strip.dockLeft ?? windowWidth - contextDockWidth;
const chromeRightEdge = mainSidebarCollapsed ? (isMac ? 74 : 0) + 108 : mainSidebarWidth + 8;
const normalRight = windowWidth - dockLeftEdge + 8;
const btnRightX = windowWidth - normalRight - 8;
const btnLeftX = btnRightX - 28;
const chromeCollide = btnLeftX < chromeRightEdge + 8;
const crumbCollide = strip.crumbLeft !== null && strip.crumbRight !== null && btnLeftX < strip.crumbRight + 8 && btnRightX > strip.crumbLeft - 8;
const dodgeIntoHeader = dockOpen && (chromeCollide || crumbCollide);
const dodgeRight = strip.dockHeaderLeft !== null ? windowWidth - strip.dockHeaderLeft : 62;
let rightPx = isWin98Theme ? (isMac ? 66 : 116) : !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? dodgeRight : normalRight;
```

**修复**：删除整套测量/避让机制，改为结构性方案：

- `sidebarOpen` 只依赖 `ws.isOpen`，不再要求 `ws.workspaceId`
- 通过 effect 查找 `[data-dock-header-slot]` 节点
- 按钮在 dock 打开时 portal 到该 slot，作为真实 flex 子节点
- 无 dock 时仅保留窗口右上角定位，并对 legacy artifact panel 保留宽度占位

```typescript
// 修复代码：查找专用 flex 插槽，结构化停靠
const sidebarOpen = ws.isOpen;
const panelOpen = !!panel?.isOpen && (panel?.artifacts.length ?? 0) > 0;
const [dockSlot, setDockSlot] = useState<HTMLElement | null>(null);
useEffect(() => {
    if (!sidebarOpen) {
        setDockSlot(null);
        return;
    }
    let cancelled = false;
    const find = () => {
        if (cancelled) return;
        const el = document.querySelector<HTMLElement>('[data-dock-header-slot]');
        if (el) setDockSlot(el);
        else setTimeout(find, 120);
    };
    find();
    return () => {
        cancelled = true;
    };
}, [sidebarOpen]);

const panelReserve = panelOpen ? (panel?.width ?? 0) + 12 : 0;
let rightPx = (isWin98Theme ? (isMac ? 66 : 116) : isMac ? 4 : 116) + panelReserve;
```

根据 commit 描述，后续 `popover` 会通过 `createPortal` 渲染进 `dockSlot`。作为 flex 子节点，按钮在任意 dock 宽度、focus 状态或主题下都无法覆盖标签页或关闭按钮，重叠在结构上被杜绝。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d5a7160a` | fix(top-strip): 将 dock header 停靠锚点限制为右缘 160px 控制簇；浮动 artifact rail 在隐藏 340ms 后真正卸载 |
| `ea2134b2` | fix(top-strip): dock header 提供专用 `[data-dock-header-slot]` flex 插槽，输出按钮 portal 入槽；移除整套测量/避让机制 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉重叠** | 中 | 输出按钮叠在 dock header 的标签页（Files / Changes / … / Tools）上。 |
| **交互障碍** | 中 | 被遮挡的标签页无法点击，按钮可能被误触打开错误面板。 |
| **视觉残影** | 低-中 | 浮动 artifact rail 图标在退场动画中断时穿透 dock tab bar，造成界面混乱。 |
| **布局漂移** | 中 | focus 切换、宽度变化时按钮位置跳变或再次重叠。 |
| **信任下降** | 低 | 同一问题反复出现，用户可能认为 UI 不稳定。 |

## 经验教训

### 1. 布局关系应由结构保证，而非 DOM 测量

命令式测量 `getBoundingClientRect()` 并用绝对定位公式计算停靠位置，极易因动态 header、focus 状态、主题、动画等场景出现测量过期。应优先使用 flex/grid 布局、插槽（slot）或 portal 将元素放入结构化的父容器中，让浏览器布局引擎保证不重叠。

**行动项**: 审查所有通过 `querySelectorAll` + `getBoundingClientRect` 计算 top strip / dock header 位置的位置逻辑，优先改为结构化的 flex slot 或 portal 方案。

### 2. 动画隐藏不等于组件卸载

`opacity: 0` 只是视觉隐藏，组件仍留在 DOM 中，可能继续接收事件、参与层叠上下文，并在动画被中断时产生 ghost。需要隐藏的装饰性/浮动 UI 应在退场动画结束后条件渲染卸载，并使用 `transitionEnd` 或定时器管理硬终态。

**行动项**: 封装统一的 `UnmountAfterTransition` 组件，管理退场动画、`visibility` 硬终态与卸载定时器，并应用到所有动画隐藏的浮动 UI。

### 3. 连续打补丁是重构信号

第一次修复只解决了“锚点范围过宽”，但用户很快又遇到 focus 切换导致的测量过期重叠。当同一区域出现多个位置公式，并且碰撞状态随布局演进不断新增时，应停止修补，转向结构性重构。

**行动项**: 当同一 UI 区域出现第 3 次类似碰撞/位置 bug 时，触发重构评审，将基于测量的布局改为结构性布局。

## 预防措施

### 短期

- [ ] 为 `ThreadResourcesButton` 添加视觉回归测试，覆盖 dock 打开/关闭、不同 dock 宽度、focus mode、win98/retro 主题、crew pill 出现等场景。
- [ ] 为 `ArtifactSidebar` 浮动 rail 添加 E2E：快速开关 dock、中断退场动画，验证 340ms 后 DOM 中不存在 floating bar。
- [ ] 审查所有 `querySelectorAll('button')` + `getBoundingClientRect()` 位置测量逻辑，标记超过 48px 顶部条带仍统计所有按钮的风险点。
- [ ] 为 `[data-dock-header-slot]` 建立文档和约定，禁止未来组件绕过该插槽自行测量 dock header。

### 长期

- [ ] 建立统一的 `DockHeaderSlot` 模式，所有需要停靠到 dock header 的按钮都必须通过 portal 使用该插槽。
- [ ] 将 top strip / dock header 布局改造为 CSS 弹性布局，减少命令式几何计算。
- [ ] 封装 `UnmountAfterTransition` 通用组件，统一管理退场动画与卸载行为。
- [ ] 为动态 header 占位元素建立注册表或占位模型，使 header 新增/删除元素时布局组件自动感知，避免测量延迟。

## 相关文档

- `src/components/ThreadResources/ThreadResourcesButton.tsx` - 输出按钮位置计算、dock slot portal、crew pill 碰撞避让
- `src/components/artifacts/ArtifactSidebar.tsx` - 浮动 artifact rail 条件卸载、`--floating-artifact-bar-bottom` CSS 变量发布与清理