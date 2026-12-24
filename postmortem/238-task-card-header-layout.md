# Postmortem: 任务卡片头部样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-238 |
| **严重级别** | P3 - 一般 (视觉/样式问题) |
| **影响范围** | 所有使用聊天界面中工具卡片、任务卡片和活动段的用户 |
| **发生时间** | 2026-09-15 |
| **持续时间** | 约 16 分钟（两个修复 commit 间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

在聊天界面中，AI 工具调用卡片、子代理任务卡片和活动段存在多处视觉样式缺陷：

1. **工具卡片宽度受限**：多个组件容器硬编码 `max-w-xl`，导致工具卡片、活动段和任务卡片在宽屏聊天界面中无法与消息气泡等宽，出现不必要的窄列和留白异常。
2. **任务卡片头部灰色补丁与底部接缝**：任务卡片 sticky 头部使用 `bg-secondary` 作为不透明填充，但卡片实际显示在 `bg-background` 的 assistant 气泡上，形成明显的灰色补丁；`CollapsibleContent` 上的 `border-t` 在展开时产生额外的底部接缝，且当头部高度存在亚像素差异时会在填充色与卡片底部边框之间留下对比缝隙。
3. **头部几何结构错位**：任务卡片头部使用 `p-3` 而非内部活动行的 `p-4`，图标和 chevron 没有统一的 `size-6` 容器，导致图标题起始位置偏移、Bot 图标无法居中于活动行的头像圆、chevron 列不对齐。

虽然严重级别为 P3，不影响实际功能，但这些问题显著降低了界面质量，破坏了用户对工具输出和子代理任务的可读性与视觉追踪。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 15:56:08 | fix(chat): full-width tool cards, flat task card header without the grey patch or bottom seam | `f14ae40f` |
| 2026-09-15 16:12:43 | fix(chat): task card header shares the inner activity row's geometry so icon, title and chevron line up | `6c948861` |

## 根因分析

### 问题 1: 工具卡片不必要地限制最大宽度

**文件**: `src/components/ChatMessageCard.tsx`, `src/components/ai-elements/activity-segment.tsx`, `src/components/ai-elements/task-tool.tsx`

**问题**：多个组件容器重复硬编码 `max-w-xl`（约 576px），导致工具卡片、活动段和任务卡片在宽屏聊天界面中无法与消息气泡等宽，形成不必要的窄列。由于同一类名被分散在多个文件中，样式不一致且难以维护。早期为限制阅读宽度而引入，但在当前布局中已经不合适，应该默认全宽，仅在特定需要时限制。

```typescript
// 问题代码
// ChatMessageCard.tsx - CollapsedToolGroup button
className="group flex w-full min-w-[300px] max-w-xl items-center gap-2 rounded-lg -ml-2.5 px-2.5 py-2 text-sm text-muted-foreground transition-colors duration-150 hover:bg-muted/50"

// ChatMessageCard.tsx - CollapsedToolGroup wrapper
<div className="min-w-[300px] max-w-xl space-y-2">

// ChatMessageCard.tsx - ToolCallBlock
<div className="space-y-2 min-w-[300px] max-w-xl">

// activity-segment.tsx - ActivitySegment root
<div className="min-w-[300px] max-w-xl text-sm">

// task-tool.tsx - TaskToolBlock container
<div className="my-3 w-full max-w-xl rounded-xl border overflow-clip">
```

**修复**：从上述所有组件中移除 `max-w-xl`，使工具卡片、活动段和任务卡片默认撑满可用宽度，与消息气泡等宽。

```typescript
// 修复代码
// ChatMessageCard.tsx - CollapsedToolGroup button
className="group flex w-full min-w-[300px] items-center gap-2 rounded-lg -ml-2.5 px-2.5 py-2 text-sm text-muted-foreground transition-colors duration-150 hover:bg-muted/50"

// ChatMessageCard.tsx - CollapsedToolGroup wrapper
<div className="min-w-[300px] space-y-2">

// ChatMessageCard.tsx - ToolCallBlock
<div className="space-y-2 min-w-[300px]">

// activity-segment.tsx - ActivitySegment root
<div className="min-w-[300px] text-sm">

// task-tool.tsx - TaskToolBlock container
<div className="my-3 w-full rounded-xl border overflow-clip">
```

### 问题 2: 任务卡片头部灰色补丁与底部接缝

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：任务卡片的 sticky 头部使用 `bg-secondary` 作为不透明填充，但卡片本身透明，实际显示的是 assistant 气泡的 `bg-background` 颜色。`bg-secondary` 导致头部呈现灰色补丁，与卡片整体视觉割裂。同时，`CollapsibleContent` 使用了 `border-t`，在展开时产生额外的顶部边框，与头部分离形成底部接缝；当头部高度存在亚像素差异时，填充色与卡片底部边框之间会留下对比缝隙，破坏整体感。

```typescript
// 问题代码
<CollapsibleTrigger className="sticky top-0 z-10 flex w-full items-start justify-between gap-4 bg-secondary p-3">
    ...
</CollapsibleTrigger>
...
<CollapsibleContent className="border-t">
```

**修复**：将 sticky 头部的填充颜色改为 `bg-background`，与 assistant 气泡背景一致，避免灰色补丁；将展开时的分隔边框移到头部自身（`isOpen && 'border-b'`），而不是放在内容容器的 `border-t` 上，消除底部接缝。同时移除 `CollapsibleContent` 的 `border-t`，让卡片边框在关闭时承担分隔作用。

```typescript
// 修复代码
<CollapsibleTrigger className={cn('sticky top-0 z-10 flex w-full items-start justify-between gap-4 bg-background p-3', isOpen && 'border-b')}>
    ...
</CollapsibleTrigger>
...
<CollapsibleContent>
```

### 问题 3: 头部几何结构与内部活动行不一致导致图标/标题/chevron 错位

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：任务卡片头部使用 `p-3`，而卡片内容区域（ActivitySegment 内部）使用 `p-4`，水平 padding 不一致导致标题起始位置偏移。此外，Bot 图标和 Chevron 图标直接以 `size-4` 渲染，没有统一的 `size-6` 容器，无法与内部活动行中的头像圆和 chevron 列对齐。gap 使用 `gap-2` 而非 `gap-2.5`，进一步加剧错位。

```typescript
// 问题代码（首次修复后仍存在的几何问题）
<CollapsibleTrigger className={cn('... bg-background p-3', isOpen && 'border-b')}>
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 min-w-0">
        <div className="flex items-center gap-2 min-w-0">
            <BotIcon className="size-4 shrink-0 text-muted-foreground" />
            ...
        </div>
        ...
    </div>
    <ChevronDownIcon className={cn('size-4 shrink-0 self-center text-muted-foreground transition-transform', isOpen && !closing && 'rotate-180')} />
</CollapsibleTrigger>
```

**修复**：将头部水平 padding 改为 `px-4`，与内容区域 `p-4` 对齐；将 Bot 图标和 Chevron 图标分别包裹在 `size-6` 的 flex 容器中，使它们占据与 ActivitySegment 头部行相同的盒子尺寸；将 gap 调整为 `gap-2.5`，确保图标、标题和 chevron 在几何上完全对齐。

```typescript
// 修复代码
<CollapsibleTrigger className={cn('... bg-background px-4 py-3', isOpen && 'border-b')}>
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 min-w-0">
        <div className="flex items-center gap-2.5 min-w-0">
            <span className="flex size-6 shrink-0 items-center justify-center">
                <BotIcon className="size-4 text-muted-foreground" />
            </span>
            ...
        </div>
        ...
    </div>
    <span className="flex size-6 shrink-0 items-center justify-center self-center">
        <ChevronDownIcon className={cn('size-4 text-muted-foreground transition-transform', isOpen && !closing && 'rotate-180')} />
    </span>
</CollapsibleTrigger>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f14ae40f` | fix(chat): full-width tool cards, flat task card header without the grey patch or bottom seam |
| `6c948861` | fix(chat): task card header shares the inner activity row's geometry so icon, title and chevron line up |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉不一致** | 低 | 工具卡片、活动段和任务卡片宽度受限，与消息气泡不等宽，宽屏下出现异常窄列 |
| **视觉缺陷** | 低 | 任务卡片头部出现灰色补丁，展开时可见底部接缝 |
| **对齐问题** | 低 | 任务卡片头部图标、标题、chevron 未与内部活动行对齐，影响扫描性 |
| **界面质量下降** | 低 | 视觉缺陷降低用户对产品设计质量的感知，但未影响实际功能 |

## 经验教训

### 1. 避免在多处硬编码相同的布局约束

`max-w-xl` 被分散在三个文件、五个组件中，导致样式不一致且难以批量修改。这种硬编码会造成“父容器默认全宽，子容器擅自限宽”的混乱局面。应当建立统一的布局 token 和组件样式约定。

**行动项**：审查所有组件中重复出现的 `max-w-*`、`p-*`、`gap-*` 等硬编码，提取为设计 token 或共享常量。

### 2. sticky 元素的背景色与边框必须与容器真实背景一致

sticky 头部需要不透明填充来遮挡下方滑动内容，但填充色必须与容器实际显示的颜色相同。`bg-secondary` 在透明卡片上显示为灰色补丁，说明在确定 sticky 元素背景时没有考虑卡片的透明性。边框应放在 sticky 元素自身（如 `border-b`），而不是放在下方内容容器的顶部（如 `border-t`），否则会形成错位接缝。

**行动项**：对所有 sticky 元素进行视觉审查，确保背景色与真实容器背景一致；建立 sticky 头部使用规范：分隔边框应在 sticky 元素上，且仅在展开/粘贴时显示。

### 3. 子组件几何结构应与父容器及兄弟组件共享相同的尺寸系统

头部使用 `p-3`，内部内容使用 `p-4`，图标使用 `size-4` 而没有 `size-6` 容器，导致即使视觉上看起来“差不多”，实际渲染时会产生细微错位。必须让头部与内容区共享相同的 padding 和图标盒子尺寸，才能保证视觉对齐。

**行动项**：为卡片类组件制定几何对齐规范：头部与内容区使用相同的水平 padding；图标、头像、chevron 统一使用固定尺寸容器；在代码审查中检查子组件与父容器的几何一致性。

## 预防措施

### 短期

- [ ] 添加视觉回归测试覆盖工具卡片、任务卡片和活动段在展开/闭合状态下的外观
- [ ] 全面搜索并移除多余的 `max-w-xl` 硬编码
- [ ] 审查所有 sticky 头部元素的背景色和边框来源

### 长期

- [ ] 将 padding、图标尺寸、gap 等设计 token 化，避免硬编码
- [ ] 建立组件级样式对齐规范，确保头部与内容区几何完全一致
- [ ] 引入 Storybook 快照测试，自动捕获视觉回归

## 相关文档

- `src/components/ChatMessageCard.tsx` - 工具卡片容器宽度调整（CollapsedToolGroup 和 ToolCallBlock）
- `src/components/ai-elements/activity-segment.tsx` - 活动段宽度调整
- `src/components/ai-elements/task-tool.tsx` - 任务卡片头部样式与几何对齐修复