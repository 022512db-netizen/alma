# Postmortem: 活动时间线开关与轨道对齐修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-242 |
| **严重级别** | P2 - 中等 (用户界面/用户体验缺陷，无数据丢失或安全风险) |
| **影响范围** | 所有使用活动时间线/轨道视图的聊天用户，涉及活动片段的展开/折叠、时间线模式切换、短线程的滚动跟随 |
| **发生时间** | 2026-09-16 01:47:47 ~ 2026-09-16 02:10:15 (+0800) |
| **持续时间** | 约 23 分钟（首个修复到最后一个修复） |
| **修复 Commits** | 6 个 |

## 事故描述

活动时间线（Activity Rail）头部控件在视觉对齐、显示时机和交互语义上存在多处缺陷，导致用户在使用聊天活动轨道时产生困惑和视觉不适：

1. **头部右边缘的 chevron 被误认为独立控件**：活动片段头部原本在行末放置了一个单独的 chevron 按钮，承担展开/折叠功能，但该按钮视觉上与左侧标签分离，用户会将其理解为一个独立操作，而实际上左侧的标签区域也是同一功能的按钮，形成了冗余且误导的交互。

2. **时间线/分组切换开关在折叠时仍显示**：当活动轨道未展开时，时间线视图切换按钮（ListTreeIcon）仍出现在头部，但此时切换无意义（折叠的活动片段总是默认展开为时间线视图），造成控件浪费和视觉噪音。

3. **时间线切换图标与轨道内 chevron 轴不对齐**：时间线切换按钮中的图标与展开后轨道内各行的 chevron 图标在水平轴上未对齐，用户滚动时能观察到两排图标错位。

4. **活动行 chevron 常驻可见**：轨道内每一行的右侧边缘始终显示 chevron，形成一整列 chevron，与行的悬停高亮语义冲突，视觉上杂乱。

5. **短线程下滚动跟随状态无法重新武装**：展开或折叠活动片段会无条件释放“跟随底部”状态，但对于内容不足以触发滚动的短线程，没有任何滚动事件会重新武装该状态，导致“滚动到底部”按钮出现在没有底部可滚动的位置。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 01:47:47 | 移除头部右边缘 chevron；修复轨道切换后 follow-bottom 重新武装 | `381101fb` |
| 2026-09-16 01:51:51 | 时间线切换开关仅在轨道展开时显示 | `e71281a8` |
| 2026-09-16 01:53:47 | 时间线切换图标通过负外边距对齐轨道 chevron 轴 | `43e0eb84` |
| 2026-09-16 02:00:15 | 重新测量：改用正外边距对齐轨道 chevron 轴 | `bfa55a80` |
| 2026-09-16 02:06:51 | 活动行 chevron 改为悬停时显示 | `afcb77a3` |
| 2026-09-16 02:10:15 | 时间线开关移至标签旁；行末不再有任何控件 | `5fc0dfc9` |

## 根因分析

### 问题 1：头部右边缘 chevron 被误认为独立控件

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：活动片段头部同时存在两个可点击元素：左侧的标签按钮和右侧的 chevron 按钮，两者都执行展开/折叠操作。右侧 chevron 因为位于行末、独立成块，视觉上被理解为独立的折叠/展开控件，但实际上左侧整个标签区域具有相同功能。这种重复控件造成语义混乱，且 chevron 始终可见，增加视觉噪音。

```typescript
// 问题代码（修复前）
<button
    type="button"
    aria-label={railOpen ? i18n.t('activity.collapse') : i18n.t('activity.expand')}
    onClick={() => {
        anchorBeforeToggle();
        if (railOpen) {
            setTimelineMode(false);
            setSelectedPhase(null);
        } else {
            setTimelineMode(true);
            setSelectedPhase(null);
        }
    }}
    className="flex size-6 shrink-0 items-center justify-center text-muted-foreground/70 transition-colors hover:text-foreground"
>
    <ChevronDownIcon className={cn('size-4 transition-transform', railOpen && 'rotate-180')} />
</button>
```

**修复**：移除行末的独立 chevron 按钮，将 disclosure 标记（ChevronDownIcon）内联到标签旁。该标记默认隐藏，悬停时显示；展开后保持旋转状态并始终可见，指示折叠路径。同一操作仅保留一个按钮。

```typescript
// 修复代码（381101fb）
<button
    type="button"
    aria-expanded={railOpen}
    aria-label={railOpen ? i18n.t('activity.collapse') : i18n.t('activity.expand')}
    className="group flex min-w-0 flex-1 items-center gap-1.5 text-left"
    onClick={() => { /* 切换逻辑 */ }}
>
    {/* 标签内容 */}
    <ChevronDownIcon
        aria-hidden
        className={cn(
            'size-3.5 shrink-0 text-muted-foreground/60 transition-[opacity,transform] duration-150',
            railOpen ? 'rotate-180 opacity-100' : 'opacity-0 group-hover/ahdr:opacity-100'
        )}
    />
</button>
```

### 问题 2：时间线模式开关在轨道折叠时仍显示

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：时间线/分组切换开关（ListTreeIcon）的渲染条件仅检查 `!allThinking && phases.length > 1`，未检查轨道是否已展开。然而在轨道折叠时，该切换控件毫无意义（折叠的活动片段默认总是展开为时间线视图）。这导致折叠行仍携带一个无法产生实际效果的控制，且占用右边缘空间。

```typescript
// 问题代码（修复前）
{!allThinking && phases.length > 1 && (
    <button
        type="button"
        aria-label={i18n.t('activity.timelineView')}
        onClick={() => {
            const next = selectedPhase !== null;
            setSelectedPhase(next ? null : lastPhaseIndex);
        }}
        className={cn(
            'flex size-6 shrink-0 items-center justify-center rounded transition-colors',
            timelineMode ? 'bg-muted text-foreground' : 'text-muted-foreground/70 hover:text-foreground'
        )}
    >
        <ListTreeIcon className="size-3.5" />
    </button>
)}
```

**修复**：在渲染条件中加入 `railOpen`，仅在轨道展开时显示时间线切换开关。

```typescript
// 修复代码（e71281a8）
{/* 注释：折叠的活动片段总是展开为时间线视图，因此折叠行不携带任何控件 */}
{!allThinking && phases.length > 1 && railOpen && (
    <button
        type="button"
        aria-label={i18n.t('activity.timelineView')}
        onClick={() => {
            const next = selectedPhase !== null;
            setSelectedPhase(next ? null : lastPhaseIndex);
        }}
        className={cn(
            'flex size-6 shrink-0 items-center justify-center rounded transition-colors',
            timelineMode ? 'bg-muted text-foreground' : 'text-muted-foreground/70 hover:text-foreground'
        )}
    >
        <ListTreeIcon className="size-3.5" />
    </button>
)}
```

### 问题 3：时间线切换图标与轨道内 chevron 轴未对齐

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：时间线切换按钮的图标（ListTreeIcon）与轨道展开后各行右侧的 chevron 图标在水平位置上存在偏差。初始实现完全没有对齐，导致视觉上两列图标错开。第一次修复（`43e0eb84`）假设行内容边缘与头部内边缘齐平，使用负外边距 `-mr-[5px]` 进行约 5px 的外悬，但现场测量发现轨道行实际结束于头部内边缘短于该位置，因此该方案仍不精确。第二次修复（`bfa55a80`）根据实际测量改为 6px 正外边距，使图标中心真正落到与行 chevron 相同的轴上。

**第一次尝试（43e0eb84）**：
```typescript
// 问题代码（对齐前）
'flex size-6 shrink-0 items-center justify-center rounded transition-colors',

// 第一次修复（43e0eb84）
// 24px 点击区外悬 5px，使 14px 图标中心与下方行 chevron 轴对齐
'flex size-6 shrink-0 items-center justify-center rounded transition-colors -mr-[5px]',
```

**第二次修正（bfa55a80）**：
```typescript
// 问题代码（43e0eb84）
// 24px 点击区外悬 5px，使 14px 图标中心与下方行 chevron 轴对齐
'flex size-6 shrink-0 items-center justify-center rounded transition-colors -mr-[5px]',

// 修复代码（bfa55a80）
// 实测：轨道行结束于头部内边缘短于齐平位置，使用正外边距 6px 对齐
'mr-[6px] flex size-6 shrink-0 items-center justify-center rounded transition-colors',
```

### 问题 4：活动行 chevron 常驻可见形成视觉噪音

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：活动轨道内的每一行（`ActivityToolRow`）在右侧边缘始终显示一个 chevron 图标，形成一整列 chevron。行的悬停高亮已经表明该行可点击，常驻 chevron 使右侧边缘显得杂乱，且与头部区域展示的 hover 时显示模式不一致。

```typescript
// 问题代码（修复前）
{showChevron && (
    <ChevronDownIcon className={cn('size-3.5 shrink-0 self-center text-muted-foreground/50 transition-transform', detailOpen && 'rotate-180')} />
)}
```

**修复**：将 chevron 改为在行悬停时淡入显示，展开后保持可见并旋转。使用 `group/arow` 实现行级悬停控制。

```typescript
// 修复代码（afcb77a3）
{showChevron && (
    <ChevronDownIcon
        className={cn(
            'size-3.5 shrink-0 self-center text-muted-foreground/50 transition-[opacity,transform] duration-150',
            detailOpen ? 'rotate-180 opacity-100' : 'opacity-0 group-hover/arow:opacity-100'
        )}
    />
)}
```

同时在行的 className 中加入 `group/arow`：

```typescript
'group/arow flex w-full items-baseline gap-1.5 rounded px-1.5 -mx-1.5 py-0.5 text-left text-sm transition-colors'
```

### 问题 5：轨道切换后 follow-bottom 状态无法重新武装

**文件**: `src/components/VirtualizedMessageList.tsx`, `src/pages/Chat.tsx`

**问题**：当用户展开或折叠活动片段时，`alma-activity-toggle` 事件会无条件将“跟随底部”状态（`followBottom` / `pinDisengagedRef`）设为 `false`，目的是防止轨道展开的动画将视口强行拉回底部。但对于内容不足以触发滚动的短线程，整个视口没有溢出，因此永远不会有滚动事件发生，导致跟随底部状态无法重新武装。结果就是“滚动到底部”按钮出现在一个没有底部可滚动的位置，用户点击后也无事发生。

**问题代码（Chat.tsx）**：
```typescript
useEffect(() => {
    const onActivityToggle = () => updateFollowBottom(false);
    window.addEventListener('alma-activity-toggle', onActivityToggle);
    return () => window.removeEventListener('alma-activity-toggle', onActivityToggle);
}, [updateFollowBottom]);
```

**问题代码（VirtualizedMessageList.tsx）**：
```typescript
useEffect(() => {
    const onActivityToggle = () => {
        pinDisengagedRef.current = true;
    };
    window.addEventListener('alma-activity-toggle', onActivityToggle);
    return () => window.removeEventListener('alma-activity-toggle', onActivityToggle);
}, []);
```

**修复**：引入 `ACTIVITY_TOGGLE_SETTLE_MS`（700ms）作为轨道展开/折叠动画稳定的等待时间。事件触发后先释放跟随状态，然后在稳定后检查滚动容器是否仍然位于底部（或内容不足以滚动）。若是，则重新武装跟随底部状态。同时新增 `isScrolledToEnd()` 方法用于后续检查。

```typescript
// 修复代码（VirtualizedMessageList.tsx）
export const ACTIVITY_TOGGLE_SETTLE_MS = 700;
// ...
isScrolledToEnd: () => {
    const scroller = scrollerElRef.current;
    if (!scroller || scroller instanceof Window) return true;
    return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 4;
},
// ...
useEffect(() => {
    let settle = 0;
    const onActivityToggle = () => {
        pinDisengagedRef.current = true;
        window.clearTimeout(settle);
        settle = window.setTimeout(() => {
            const scroller = scrollerElRef.current;
            if (!scroller || scroller instanceof Window) return;
            if (scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 4) {
                pinDisengagedRef.current = false;
            }
        }, ACTIVITY_TOGGLE_SETTLE_MS);
    };
    window.addEventListener('alma-activity-toggle', onActivityToggle);
    return () => {
        window.clearTimeout(settle);
        window.removeEventListener('alma-activity-toggle', onActivityToggle);
    };
}, []);
```

```typescript
// 修复代码（Chat.tsx）
useEffect(() => {
    let settle = 0;
    const onActivityToggle = () => {
        updateFollowBottom(false);
        window.clearTimeout(settle);
        settle = window.setTimeout(() => {
            if (virtualizedListRef.current?.isScrolledToEnd()) updateFollowBottom(true);
        }, ACTIVITY_TOGGLE_SETTLE_MS);
    };
    window.addEventListener('alma-activity-toggle', onActivityToggle);
    return () => {
        window.clearTimeout(settle);
        window.removeEventListener('alma-activity-toggle', onActivityToggle);
    };
}, [updateFollowBottom]);
```

### 问题 6：时间线开关与标签并列时的加宽策略

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：最终修复中，将时间线切换开关（ListTreeIcon）移到标签旁，并移除了行末误用的 chevron 控件。为使整个行（除图标外的空白区域）仍可点击切换轨道，在末尾添加了一个 `flex-1` 且 `tabIndex={-1}` 的隐藏按钮来填充剩余空间。该操作确保悬停高亮与点击行为保持一致，同时不引入额外的可聚焦控件。

**修复代码（5fc0dfc9）**：
```typescript
// 定义 toggleRail 统一处理
const toggleRail = () => {
    anchorBeforeToggle();
    setTimelineMode(!railOpen);
    setSelectedPhase(null);
};
// ...
// 主标签按钮移除 flex-1
className="group flex min-w-0 items-center gap-1.5 text-left"
onClick={toggleRail}
// ...
// 末尾添加不可聚焦的填充按钮
<button type="button" tabIndex={-1} aria-hidden className="h-full min-w-0 flex-1 cursor-pointer" onClick={toggleRail} />
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始活动片段头部实现 | 设计中引入行末独立 chevron 按钮，与标签按钮功能重复 |
| 初始 follow-bottom 事件处理 | 未考虑无滚动场景下的重新武装 |
| 初始时间线开关渲染条件 | 未将 `railOpen` 纳入显示条件 |
| 初始对齐方式 | 未进行实际测量，仅依赖假设 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `381101fb` | 移除头部右边缘 chevron；修复轨道切换后 follow-bottom 重新武装；新增 `isScrolledToEnd` |
| `e71281a8` | 时间线切换开关仅在轨道展开时显示 |
| `43e0eb84` | 时间线切换图标通过负外边距尝试对齐轨道 chevron 轴 |
| `bfa55a80` | 重新测量并修正对齐，改用正外边距 |
| `afcb77a3` | 活动行 chevron 改为悬停时显示 |
| `5fc0dfc9` | 时间线开关移至标签旁；行末不再有任何控件；添加填充按钮统一整行点击 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉混乱** | 中 | 头部右边缘 chevron 和行内常驻 chevron 造成冗余视觉元素 |
| **交互误导** | 中 | 独立的 chevron 让用户认为折叠/展开是单独操作，而实际整行可点击 |
| **功能性误导** | 低 | 折叠状态下显示的时间线切换按钮无实际效果 |
| **视觉错位** | 低 | 时间线切换图标与轨道 chevron 未对齐，影响界面精致度 |
| **滚动状态错误** | 中 | 短线程出现无底的“滚动到底部”按钮 |

## 经验教训

### 1. 避免同一操作在视觉上产生多个独立控件

**详细**：头部标签和行末 chevron 两个按钮执行相同功能，但视觉上表现为两个独立控件，违背了“一个操作一个入口”的交互原则。辅助指示符（如 chevron、disclosure）应内联到主按钮中，并利用悬停状态控制显隐，而非独立放置。

**行动项**: 审查所有头部行和列表行，禁止在行末放置与主操作重复的独立按钮；在 UI 评审中检查重复操作入口。

### 2. 控件仅在上下文有意义时渲染

**详细**：时间线切换开关在轨道折叠时无意义，但渲染条件未结合 `railOpen`。开发者应明确每个控件的有效性上下文，并在渲染条件中反映。

**行动项**: 建立 UI 状态机，明确每个控件的使能条件；代码评审时检查条件渲染是否包含上下文状态。

### 3. 视觉对齐需要实测而非假设

**详细**：两次对齐修复表明，仅通过 CSS 假设（如负外边距）容易产生偏差。应使用实际测量（例如 DevTools 量测、视觉回归测试）来确定间距值，避免多次返工。

**行动项**: 对固定尺寸图标与相邻元素对齐要求，优先使用共享间距令牌或通过视觉回归测试验证；避免使用 magic number 并在注释中说明测量方式。

### 4. 异步 UI 状态必须处理无事件场景

**详细**：释放 follow-bottom 后依赖滚动事件重新武装，但短线程永远不会产生滚动事件，导致状态卡死。应在动画/布局稳定后主动检查状态，而非依赖不可靠的后续事件。

**行动项**: 审查所有依赖事件重新武装的状态，增加稳定后的主动检查；为短线程场景添加 E2E 测试。

## 预防措施

### 短期
- [ ] 为活动片段头部和行编写组件单元测试，验证控件显示条件与可访问性属性
- [ ] 增加视觉回归测试覆盖活动轨道展开/折叠状态下的对齐
- [ ] 添加短线程下活动片段展开/折叠的 E2E 测试，验证 follow-bottom 状态恢复
- [ ] 在 UI 评审清单中加入“重复操作入口”和“控件上下文有效性”检查项

### 长期
- [ ] 建立统一的间距和对齐系统，减少 magic number 使用
- [ ] 实现基于状态机的 UI 组件，使控件渲染条件可推导
- [ ] 引入自动化视觉回归测试并纳入 CI，防止对齐类回归
- [ ] 对滚动跟随逻辑抽取通用 hook，统一处理动画稳定后的状态重算

## 相关文档

- `src/components/ai-elements/activity-segment.tsx` - 活动片段头部与轨道行的 UI 结构、时间线切换开关、hover 显隐
- `src/components/VirtualizedMessageList.tsx` - 虚拟列表滚动逻辑，新增 `isScrolledToEnd` 与稳定定时器
- `src/pages/Chat.tsx` - 聊天页面 follow-bottom 状态管理，轨道切换后的重新武装逻辑