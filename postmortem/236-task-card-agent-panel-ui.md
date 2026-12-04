# Postmortem: 任务卡片与智能体面板 UI 修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-236 |
| **严重级别** | P3 - 一般 (UI 视觉/交互质量问题) |
| **影响范围** | 使用子代理任务卡片、Skill 结果视图、侧边栏置顶线程折叠、Crew 任务面板的用户 |
| **发生时间** | 2026-09-15 14:07 ~ 2026-09-15 14:13 |
| **持续时间** | 约 6 分钟（首个修复提交至最后一个修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及多个 UI 组件在不同场景下的视觉与交互缺陷，主要来源为用户报告与设计层级/交互状态管理不一致。具体表现包括：

1. **任务卡片“卡中卡”问题**：子代理任务的 Result 区域外层有一个 `rounded-md border border-muted bg-muted/40` 的盒子，而 Markdown 结果自身又会渲染出带边框的代码块，导致“卡片套卡片”的双重边框和圆角层级混乱。
2. **子代理卡片圆角层级错误**：子代理卡片容器使用 `rounded-md`，但聊天级块使用 `rounded-xl`，内部与外部圆角读起来像两个不同组件系列。
3. **最终文本重复展示**：子代理的最终文本本身就是 Task 的 Result，但 transcript 的最后一个文本块与 Result 区域逐字重复，用户会看到相同内容出现两次。
4. **置顶线程折叠无过渡动画**：折叠置顶区域时 DOM 被直接卸载，没有高度过渡，导致页面突然跳动；同时隐藏区域未禁用键盘焦点。
5. **子代理卡片展开/收起无动画**：用户手动折叠子代理卡片时内容瞬间消失，没有高度过渡，体验突兀，且可能与列表滚动跟随行为互相干扰。
6. **Crew 任务卡片底部留白不足**：Crew Mission 卡片只有上边距，缺少下边距，多条任务用 border-top 分隔时内容会紧贴下一个边框。

本次为 P3 级别 UI/交互缺陷，不涉及数据丢失、安全或功能不可用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 14:07:51 | fix(task-card): flat result block, card radius, no duplicated final text | `827e989f` |
| 2026-09-15 14:13:44 | fix(ui): glide subagent card and pinned section toggles, pad crew missions | `b296b7e0` |

## 根因分析

### 问题 1: Task 结果块外层包裹导致“卡中卡”

**文件**: `src/components/ai-elements/task-tool.tsx`、`src/components/ai-elements/tool.tsx`

**问题**：Task 工具的结果使用 Markdown 渲染，代码块自身会绘制带边框和圆角的 `code-block`。原实现又在外面包了一层 `rounded-md border border-muted bg-muted/40` 容器，导致外层 `rounded-md` 容器套住内层 `rounded-xl` 代码块，双重边框和圆角层级混乱。

```typescript
// 问题代码
<div className="rounded-md border border-muted bg-muted/40 p-3 text-sm">
    <Response>{displayResult}</Response>
</div>
```

Skill 结果视图也存在同样问题：

```typescript
// 问题代码
<div className="rounded-md border border-muted bg-muted/40 px-4 py-3 text-sm max-h-[60vh] overflow-auto">
    <Response className="text-sm">{markdown}</Response>
</div>
```

**修复**：去掉外层盒子，让 Markdown 结果在标题下方平铺渲染；同时新增 `RESULT_MARKDOWN_CLASS` 来统一 Markdown 代码块的圆角和边距。Skill 结果视图也同步修改为扁平结构。

```typescript
// 修复代码 - task-tool.tsx
<Response className={RESULT_MARKDOWN_CLASS}>{displayResult}</Response>
```

```typescript
// 修复代码 - tool.tsx
<div className="max-h-[60vh] overflow-auto">
    <Response className={RESULT_MARKDOWN_CLASS}>{markdown}</Response>
</div>
```

---

### 问题 2: 子代理卡片圆角与聊天级块不一致

**文件**: `src/components/ai-elements/task-tool.tsx`、`src/components/ai-elements/tool.tsx`

**问题**：子代理卡片容器使用 `rounded-md`，而聊天级块使用 `rounded-xl`。内层代码块使用 `rounded-xl`，外层容器却是 `rounded-md`，内外圆角半径倒置，视觉上不属于同一层级。

```typescript
// 问题代码
<div className="my-3 w-full max-w-xl rounded-md border overflow-clip" data-subagent-task-id={resumeTaskId || undefined}>
```

**修复**：将子代理卡片容器提升为 `rounded-xl`，并通过新增的 `CARD_CODE_BLOCK_CLASS` 让卡片内部的 fenced code block 强制使用 `rounded-md`，使圆角层级从外到内依次递减。

```typescript
// 修复代码
<div className="my-3 w-full max-w-xl rounded-xl border overflow-clip" data-subagent-task-id={resumeTaskId || undefined}>
```

同时新增样式常量：

```typescript
// 新增于 tool.tsx
export const CARD_CODE_BLOCK_CLASS = '[&_[data-streamdown=code-block]]:rounded-md';
export const RESULT_MARKDOWN_CLASS = `text-sm [&_[data-streamdown=code-block]]:my-0 ${CARD_CODE_BLOCK_CLASS}`;
```

---

### 问题 3: 子代理最终文本在 transcript 与 RESULT 中重复

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：子代理的最后一段文本实际上就是 Task 的结果文本。但 transcript 渲染会原样显示该文本块，同时下方 Result 区域又会再次显示同一内容，导致用户看到完全相同的一段话出现两次。

```typescript
// 问题代码
const renderParts = (subagentMessage: SubagentMessage) => {
    const parts = subagentMessage.message.parts;
    // ...
    return groups.map((group, gi) => { ... });
};
```

**修复**：归一化 Result 文本，并在渲染最后一轮子代理消息时，如果 transcript 尾部文本块与 Result 文本相同，则丢弃该尾部副本。以带标签的 Result 区域为准。

```typescript
// 修复代码
const normalizedResult = displayResult?.trim() ?? '';
const renderParts = (subagentMessage: SubagentMessage, isLastRun: boolean) => {
    // ...
    const tail = groups[groups.length - 1];
    if (isLastRun && normalizedResult && tail?.kind === 'text' && tail.text.trim() === normalizedResult) {
        groups.pop();
    }
    // ...
};
```

---

### 问题 4: 置顶线程折叠使用条件渲染，无过渡且丢失交互状态

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：置顶线程区域折叠时使用条件渲染 `{!pinnedSectionCollapsed && ( ... )}`。折叠后 DOM 立即卸载，高度瞬间变为 0，无法产生平滑动画；展开时重新挂载还可能丢失焦点和交互状态。同时，折叠后隐藏区域没有禁用键盘焦点，键盘用户可能进入不可见区域。

```typescript
// 问题代码
{!pinnedSectionCollapsed && (
    <div className="mt-1 space-y-1">
        {pinnedThreads.length === 0 && ( ... )}
        {pinnedThreads.map(thread => { ... })}
    </div>
)}
```

**修复**：改为保持内容挂载，通过 `grid-template-rows: 0fr → 1fr` 实现高度过渡；外层通过 `inert` 和 `aria-hidden` 在折叠时禁用焦点与命中测试。

```typescript
// 修复代码
<div
    className={cn(
        'grid transition-[grid-template-rows] duration-200 ease-out',
        pinnedSectionCollapsed ? 'grid-rows-[0fr]' : 'grid-rows-[1fr]'
    )}
    {...({ inert: pinnedSectionCollapsed ? '' : undefined } as Record<string, unknown>)}
    aria-hidden={pinnedSectionCollapsed || undefined}
>
    <div className="min-h-0 overflow-hidden">
        <div className="pt-1 space-y-1">
            {pinnedThreads.length === 0 && ( ... )}
            {pinnedThreads.map(thread => { ... })}
        </div>
    </div>
</div>
```

---

### 问题 5: 子代理卡片手动折叠缺少高度过渡动画

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：旧版 `handleOpenChange` 在用户手动折叠/展开子代理卡片时直接调用 `setIsOpen(open)`，内容立即卸载或挂载，没有高度过渡。此外，程序化的自动展开/收起与用户手动操作共用同一路径，无法区分，可能与列表滚动跟随行为互相干扰。

```typescript
// 问题代码
const handleOpenChange = useCallback((open: boolean) => {
    if (!open) {
        userCollapsedRef.current = true;
    }
    setIsOpen(open);
}, []);
```

**修复**：引入 `runHeightTransition`，在用户手动关闭时先测量当前高度，并通过双 `requestAnimationFrame` 设置高度过渡动画，动画结束后再卸载内容。通过 `closing` 状态在折叠过程中保持内容挂载。程序化打开/关闭保持即时，避免和滚动跟随冲突。同时遵循 `prefersReducedMotion` 偏好。

```typescript
// 修复代码
const runHeightTransition = useCallback(
    (fromHeight: number, toHeight: number, onDone?: () => void) => {
        const heightWrapper = heightWrapperRef.current;
        if (!heightWrapper) {
            onDone?.();
            return;
        }
        if (cleanupTimerRef.current !== null) {
            window.clearTimeout(cleanupTimerRef.current);
            cleanupTimerRef.current = null;
        }
        if (animationFrameRef.current !== null) {
            window.cancelAnimationFrame(animationFrameRef.current);
            animationFrameRef.current = null;
        }

        heightWrapper.style.transition = 'none';
        heightWrapper.style.height = `${fromHeight}px`;
        heightWrapper.style.overflow = 'hidden';
        heightWrapper.getBoundingClientRect();

        animationFrameRef.current = window.requestAnimationFrame(() => {
            heightWrapper.style.transition = 'height 260ms cubic-bezier(0.22, 1, 0.36, 1)';
            heightWrapper.style.height = `${toHeight}px`;
            animationFrameRef.current = null;
        });

        cleanupTimerRef.current = window.setTimeout(() => {
            cleanupTimerRef.current = null;
            if (onDone) onDone();
            else clearHeightAnimation();
        }, 300);
    },
    [clearHeightAnimation]
);

const [closing, setClosing] = useState(false);
const openAnimationPendingRef = useRef(false);
const handleOpenChange = useCallback(
    (open: boolean) => {
        if (open) {
            openAnimationPendingRef.current = !prefersReducedMotion;
            setClosing(false);
            setIsOpen(true);
            return;
        }
        userCollapsedRef.current = true;
        const heightWrapper = heightWrapperRef.current;
        if (prefersReducedMotion || !heightWrapper) {
            setIsOpen(false);
            return;
        }
        setClosing(true);
        runHeightTransition(Math.round(heightWrapper.getBoundingClientRect().height), 0, () => {
            setIsOpen(false);
            setClosing(false);
        });
    },
    [prefersReducedMotion, runHeightTransition]
);
```

---

### 问题 6: Crew Mission 卡片缺少底部内边距

**文件**: `src/components/AgentCrewPanel.tsx`

**问题**：Crew Mission 卡片只有顶部内边距 `pt-4`，没有底部内边距。多个任务卡片通过 `border-t` 分隔时，内容会紧贴下一个边框，视觉上显得拥挤。

```typescript
// 问题代码
<section className="border-border/50 pt-4 first:pt-0 [&:not(:first-child)]:border-t">
```

**修复**：将顶部内边距改为上下内边距 `py-4`，并增加 `last:pb-0` 避免最后一个卡片底部多余留白。

```typescript
// 修复代码
<section className="border-border/50 py-4 first:pt-0 last:pb-0 [&:not(:first-child)]:border-t">
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b296b7e0` | fix(ui): glide subagent card and pinned section toggles, pad crew missions |
| `827e989f` | fix(task-card): flat result block, card radius, no duplicated final text |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉层级混乱** | 中 | Result/Skill 结果区出现“卡中卡”，双重边框和圆角层级不一致 |
| **内容重复** | 中 | 子代理最终文本在 transcript 与 Result 区域重复展示，增加阅读负担 |
| **交互突兀** | 低 | 置顶线程折叠和子代理卡片折叠无过渡动画，页面瞬间跳动 |
| **布局拥挤** | 低 | Crew Mission 卡片底部留白不足，内容紧贴分隔边框 |
| **可访问性** | 低 | 置顶区域折叠后未禁用焦点，键盘用户可能进入不可见区域 |

## 经验教训

### 1. 建立统一的组件层级与圆角规范

**问题**：子代理卡片、结果块、代码块、聊天级块各自使用不同圆角半径，缺少统一的层级规范，导致嵌套时出现“卡中卡”和圆角倒置。

**行动项**: 定义容器/卡片/代码块的圆角等级（例如 `rounded-xl` → `rounded-md` → `rounded-sm`），并在组件库中通过常量复用，禁止随意组合。

### 2. 折叠/展开应使用 CSS 动画并保持 DOM 挂载

**问题**：条件渲染直接卸载 DOM 导致高度瞬间归零、焦点丢失、状态重置，无法实现平滑过渡。

**行动项**: 对折叠/展开类交互统一采用 `grid-template-rows: 0fr/1fr` 或 `height` 动画方案，保持内容挂载；同时使用 `inert`/`aria-hidden` 禁用隐藏区域交互。

### 3. 展示层需要识别并消除语义重复内容

**问题**：transcript 尾部文本与 Result 区域来自同一数据源，但渲染层没有去重，导致用户看到逐字重复。

**行动项**: 在渲染关联数据时增加归一化/去重逻辑，明确“有标签的正式结果优先于普通 transcript 展示”。

## 预防措施

### 短期

- [ ] 审查所有工具结果、技能结果、子代理卡片中的嵌套容器，移除不必要的边框/背景包装。
- [ ] 替换侧边栏及任务卡片中所有直接条件渲染的折叠逻辑为 CSS 过渡方案。
- [ ] 统一 `data-streamdown=code-block` 的圆角样式，通过 `CARD_CODE_BLOCK_CLASS` 等常量复用。
- [ ] 为折叠隐藏区域补充 `inert`/`aria-hidden`，确保键盘焦点不会进入不可见内容。

### 长期

- [ ] 建立 UI 设计系统文档，明确卡片层级、圆角半径、边框规则和间距规范。
- [ ] 开发可复用的 `Collapsible`/`Collapse` 组件，内置高度动画、`prefersReducedMotion` 和可访问性处理。
- [ ] 添加视觉回归测试（如 Storybook + Chromatic）覆盖卡片嵌套、折叠展开等关键状态。

## 相关文档

- `src/components/ai-elements/task-tool.tsx` - 子代理任务卡片主组件，修复圆角、结果扁平化、重复文本、高度过渡动画
- `src/components/ai-elements/tool.tsx` - 工具结果与 Skill 结果视图，新增代码块圆角与 Markdown 结果样式常量
- `src/components/ProjectSidebar.tsx` - 侧边栏置顶线程折叠逻辑，改为 `grid-template-rows` 过渡并添加 `inert`
- `src/components/AgentCrewPanel.tsx` - Crew Mission 卡片间距调整，补充底部内边距