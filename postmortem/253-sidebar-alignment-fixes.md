# Postmortem: 侧边栏对齐修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-253 |
| **严重级别** | P3 - 轻微（视觉对齐问题，不影响功能） |
| **影响范围** | 所有使用项目侧边栏的用户，尤其是折叠分组视图下的未读点与计数徽章对齐 |
| **发生时间** | 2026-09-17 00:08 ~ 2026-09-17 18:12 |
| **持续时间** | 约 18 小时（从首次修复提交到最终修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

在项目侧边栏的折叠分组标题中，蓝色未读点与线程计数徽章之间存在视觉对齐缺陷。初始状态下，未读点直接位于计数徽章之前，由于徽章宽度随数字位数变化（例如 16 与 176 的宽度不同），未读点的横向位置也随之漂移，无法在多个分组之间形成统一的列。

首次修复（`39499648`）为计数徽章包裹了一个固定 30px 宽度的右对齐槽，成功将未读点对齐到同一列。但该方案引入了两个新的对齐问题：

1. **四位数溢出**：固定 30px 宽度假设最大三位数，当计数达到四位数（如 1000+）时，徽章溢出槽位，再次将其所在行的未读点推向一侧。
2. **Uncategorized 分组偏移**：Uncategorized 分组没有项目卡片按钮，因此其行缺少该按钮所占的约 18px 宽度，导致其计数徽章比其他项目分组向右偏移约 20px，破坏了计数列的整齐度。

最终修复（`bebe6c4d`）将固定宽度槽改为根据侧边栏中最宽计数动态计算宽度，并为 Uncategorized 行渲染一个不可见且无交互的等宽卡片按钮占位，从而保证了所有行的计数徽章右边缘对齐在同一像素上，未读点也保持独立列。

该问题仅影响视觉呈现，不影响任何功能或数据完整性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-17 00:08 | 首次修复：为计数徽章包裹固定宽度右对齐槽，使未读点对齐在同一列 | `39499648` |
| 2026-09-17 18:12 | 优化修复：动态计算槽宽度并渲染不可见卡片按钮，实现计数右边缘对齐 | `bebe6c4d` |

## 根因分析

### 问题 1：未读点与计数徽章直接相邻，缺少独立对齐槽

**文件**: `src/components/ProjectSidebar.tsx`（约第 1376 行）

**问题**：未读点 `<span>` 直接位于计数徽章 `<span>` 之前，两者之间没有固定的布局容器。由于计数徽章的宽度取决于计数值（1 位、2 位、3 位数字宽度不同），未读点的横向位置随着徽章宽度的变化而漂移，导致不同分组之间的未读点无法对齐在同一列。

```tsx
// 问题代码
{showGroupUnreadDot && <span className="w-1.5 h-1.5 rounded-full bg-sky-400/70 flex-shrink-0" title={t('sidebar.unreadCompletion')} />}
<span className="inline-flex items-center rounded-[4px] bg-foreground/[0.045] px-1.5 py-0 text-[10px] font-medium text-muted-foreground/70 tabular-nums">
    {groupThreadCount}
</span>
```

**修复**：将计数徽章包裹在一个固定宽度的右对齐槽中，使得徽章的宽度变化不再影响其左侧的未读点位置。

```tsx
// 修复代码（首次修复）
<span className="inline-flex min-w-[30px] shrink-0 justify-end">
    <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.045] px-1.5 py-0 text-[10px] font-medium text-muted-foreground/70 tabular-nums">
        {groupThreadCount}
    </span>
</span>
```

### 问题 2：固定宽度槽假设最大三位数，未处理四位数溢出

**文件**: `src/components/ProjectSidebar.tsx`（约第 1376 行）

**问题**：首次修复使用的 `min-w-[30px]` 是硬编码的固定宽度，设计上假设计数最多三位数。当计数值达到四位数时（例如 1000+），徽章的实际宽度（内边距 + 4 位数字）会超过 30px，导致徽章溢出槽位，从而再次将未读点推向一侧，破坏了首修复试图实现的对齐效果。

```tsx
// 问题代码（来自首次修复）
<span className="inline-flex min-w-[30px] shrink-0 justify-end">
    <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.045] px-1.5 py-0 text-[10px] font-medium text-muted-foreground/70 tabular-nums">
        {groupThreadCount}
    </span>
</span>
```

**修复**：不再使用固定像素宽度，而是通过 `useMemo` 计算侧边栏中所有分组计数的最大位数，使用 `calc(${digits}ch + 12px)` 动态设置槽的最小宽度。`ch` 单位在 `tabular-nums` 字体中等于一个数字的宽度，12px 对应徽章的水平内边距。这样槽宽度始终容纳最宽的计数，右对齐后所有徽章的右边缘对齐在同一像素。

```tsx
// 计算槽宽度
const countSlotStyle = useMemo(() => {
    let digits = 1;
    groupThreadCounts.forEach(count => {
        digits = Math.max(digits, String(count).length);
    });
    return { minWidth: `calc(${digits}ch + 12px)` };
}, [groupThreadCounts]);

// 应用动态槽宽度
<span className="inline-flex shrink-0 justify-end text-[10px] tabular-nums" style={countSlotStyle}>
    <span className="inline-flex items-center rounded-[4px] bg-foreground/[0.045] px-1.5 py-0 font-medium text-muted-foreground/70">
        {groupThreadCount}
    </span>
</span>
```

### 问题 3：Uncategorized 分组缺少项目卡片按钮导致行结构不一致

**文件**: `src/components/ProjectSidebar.tsx`（约第 1384 行）

**问题**：计数徽章之后原本有一个项目卡片按钮（`<Button>`），仅当 `workspace` 存在时才渲染。Uncategorized 分组没有对应的 `workspace`，因此该按钮被完全省略。这导致 Uncategorized 行的总宽度比其他项目分组行少了约 18px（按钮宽度），由于行内元素采用弹性布局，计数徽章及其左侧的未读点整体向右偏移约 20px，破坏了计数徽章列的垂直对齐。首次修复使用固定 30px 槽并未解决此问题，因为缺失按钮的宽度仍会影响行内元素的布局位置。

```tsx
// 问题代码
{workspace && (
    <Button
        variant="ghost"
        size="icon"
        className="h-[18px] w-[18px] rounded-md opacity-0 group-hover:opacity-100 transition-all duration-200 text-muted-foreground/70 hover:text-foreground hover:bg-transparent dark:hover:bg-transparent flex-shrink-0"
        onClick={e => {
            e.stopPropagation();
            setCardWorkspace(workspace);
        }}
        title={t('projectCard.open')}
    >
        <IdCard size={12} />
    </Button>
)}
```

**修复**：始终渲染该按钮，但根据 `workspace` 是否存在动态调整样式和交互属性。对于 Uncategorized 行，按钮保持不可见（`opacity-0`）、不可交互（`pointer-events-none`、`tabIndex={-1}`）且无提示标题。这样所有行具有完全相同的几何结构，Uncategorized 的计数徽章与其他项目分组的计数徽章位于同一列。

```tsx
// 修复代码
<Button
    variant="ghost"
    size="icon"
    className={cn(
        'h-[18px] w-[18px] rounded-md opacity-0 transition-all duration-200 text-muted-foreground/70 hover:text-foreground hover:bg-transparent dark:hover:bg-transparent flex-shrink-0',
        workspace ? 'group-hover:opacity-100' : 'pointer-events-none'
    )}
    aria-hidden={!workspace}
    tabIndex={workspace ? undefined : -1}
    onClick={e => {
        e.stopPropagation();
        if (workspace) setCardWorkspace(workspace);
    }}
    title={workspace ? t('projectCard.open') : undefined}
>
    <IdCard size={12} />
</Button>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `39499648` | fix(sidebar): align project-group unread dots in one column |
| `bebe6c4d` | fix(sidebar): right-align every project count on one edge |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉错位** | 轻微 | 未读点未对齐，计数徽章右边缘未对齐，Uncategorized 分组计数偏移 |
| **视觉噪音** | 轻微 | 四位数计数溢出固定槽，使未读点再次漂移 |
| **用户体验下降** | 轻微 | 侧边栏视觉不一致，影响用户对分组状态的快速识别 |

该问题不涉及数据丢失、安全风险或功能失效，仅影响界面美观度和用户感知一致性。

## 经验教训

### 1. 固定像素宽度不适合动态内容

硬编码的 `min-w-[30px]` 无法适应位数变化的内容。在设计包含动态数字或文本的 UI 元素时，应使用基于内容度量的动态宽度（如 `ch` 单位）或弹性布局，而不是假设最大长度。

**行动项**: 审查代码库中所有使用固定宽度容纳动态内容的场景，评估是否需要改为动态计算。

### 2. 条件渲染会破坏布局稳定性

条件渲染 `{workspace && <Button/>}` 会导致不同数据状态下 DOM 结构不一致，进而影响相邻元素的定位。对于需要保持布局对齐的场景，应始终渲染占位元素，通过 CSS 控制可见性，而不是直接移除 DOM 节点。

**行动项**: 建立 UI 开发规范：对于影响对齐的相邻元素，禁止使用条件渲染切换可见性，应使用 CSS `visibility`/`opacity` 加交互禁用。

### 3. UI 对齐修复需要验证边界情况

首次修复只考虑了常规 1-3 位数的场景，未验证 Uncategorized 分组和四位数计数等边界情况。视觉回归测试应覆盖各种数据状态。

**行动项**: 为侧边栏组件添加 Storybook 故事，覆盖 1 位、2 位、3 位、4 位计数以及 Uncategorized 分组等场景，并集成视觉回归测试。

## 预防措施

### 短期
- [ ] 添加侧边栏在不同计数位数和 Uncategorized 场景下的视觉回归测试
- [ ] 审查侧边栏其他可能使用固定宽度或条件渲染影响对齐的代码
- [ ] 将 `countSlotStyle` 的计算逻辑抽离为独立工具函数，便于测试和复用

### 长期
- [ ] 引入 CSS Grid/Flexbox 布局规范，使用 `gap` 和 `justify-content` 实现对齐，避免手动固定宽度
- [ ] 建立组件级视觉测试框架（如 Percy 或 Chromatic）覆盖侧边栏所有状态
- [ ] 在代码评审中重点关注条件渲染对布局稳定性的影响

## 相关文档

- `src/components/ProjectSidebar.tsx` - 项目侧边栏组件，包含分组标题、计数徽章、未读点和项目卡片按钮的布局逻辑。