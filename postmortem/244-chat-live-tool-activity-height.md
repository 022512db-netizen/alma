# Postmortem: 聊天实时工具活动高度跳动

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-244 |
| **严重级别** | P2 - 中等 (用户体验/交互问题) |
| **影响范围** | 所有在 AI 流式生成期间查看实时工具活动的聊天用户；涉及流式消息气泡、ActivitySegment、子代理卡片滚动区域 |
| **发生时间** | 2026-09-16 13:44 ~ 14:04 (+0800) |
| **持续时间** | 约 20 分钟（修复窗口）；该视觉跳动问题自实时工具活动功能存在以来持续出现 |
| **修复 Commits** | 2 个 |

## 事故描述

当 AI 正在生成回复并执行工具调用时，聊天界面采用底部锚定布局。此时，最下方的流式消息一旦发生高度收缩，底部参考点不变，上方所有内容都会被向下推；下一次流式内容增长时，上方内容又被推回原位。

实时工具活动中存在大量“先变高、再变矮”的场景：

- ActivitySegment 从“Exploring 8 files”（8 行）切换为一行“Thinking”；
- 工具分段在回复正文开始后折叠回 32px 头部；
- 子代理卡片内部的活动轨道发生同样的阶段切换收缩；
- stacked tool list 中不同工具行高差异导致连续跳动。

第一次修复前，实测在一次 phase swap 中，位于活动区块上方的页面内容会产生超过 **170px** 的位移。第一次修复后，跳动被高水位 `min-height` 抑制，但暴露出第二个问题：当一段很长的思考后紧跟一个很矮的单行工具结果时，被 floor 撑住的外层盒子会留下一整屏空白；如果不 floor，则会把读者直接甩回上一条消息。

两个修复提交共同完成了两层治理：

1. `b33357b1` 引入 `useLiveHeightFloor`，保证流式消息和子代理卡片在活动期间只增不减；
2. `8a2ff58b` 从内容模型上消除流式期间的大幅收缩，使活动轨道在 live 状态变为完整时间线，只追加不替换，同时让高度 floor 观察真实内容元素，并限制最大空白高度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 13:44 | 第一次修复：实时工具活动不再导致线程上下跳动 | `b33357b1` |
| 2026-09-16 14:04 | 第二次修复：实时工具活动在回合中不再收缩，长思考后不再空白或跳动 | `8a2ff58b` |

## 根因分析

### 核心问题：底部锚定布局中，实时活动区块允许收缩

聊天线程是底部锚定视图：当流式消息位于底部且高度变小时，布局必须保持底部边缘不动，于是上方内容被向下推；当下一次增长时，上方内容又被推回。实时工具活动恰好高度变化频繁，因此每次收缩都会带来肉眼可见的跳动。

### 问题 1: 流式消息气泡没有任何高度保持机制

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：流式工具活动期间，消息气泡高度完全由实时内容决定。阶段切换导致内容变矮时，气泡同步变矮，从而推动整个线程。

```typescript
// 问题代码
// ChatMessageCard.tsx 中流式消息气泡没有高度下限约束
const showSketchingOrb =
    message.message.role === 'assistant' && isStreaming && messageContentEmpty;

return (
    <>
        <Message from={message.message.role}>
            <MessageContent
                className={
                    animateUserEntry === 'full'
                        ? 'message-user-entry'
                        : animateUserEntry === 'sheen-only'
                          ? 'message-user-sheen-continue'
                          : undefined
                }
            >
```

**修复**：为流式消息气泡引入 `useLiveHeightFloor`。在消息仍处于 streaming 状态时，使用 `ResizeObserver` 将 `min-height` 提升到曾经出现过的最高高度，并且永远不降低。这样流式消息只能增长，而底部锚定布局对“只增长”的区块不会产生上下跳动。回合结束后，通过 240ms 过渡缓动释放 floor；对 `prefers-reduced-motion: reduce` 用户则立即释放。

```typescript
// 修复代码
const showSketchingOrb =
    message.message.role === 'assistant' && isStreaming && messageContentEmpty;

// The live message may only grow: a bottom-anchored thread bounces on every
// shrink of the block above the bottom.
const liveBodyRef = useRef<HTMLDivElement>(null);
useLiveHeightFloor(liveBodyRef, isStreaming);

return (
    <>
        <Message from={message.message.role}>
            <MessageContent
                bodyRef={liveBodyRef}
                className={
                    animateUserEntry === 'full'
                        ? 'message-user-entry'
                        : animateUserEntry === 'sheen-only'
                          ? 'message-user-sheen-continue'
                          : undefined
                }
            >
```

### 问题 2: 活动轨道在 live 阶段替换内容，导致阶段切换产生大幅收缩

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：原始设计中，live 状态的活动轨道只跟随当前 live phase。阶段切换时，例如从一段很长的 thought 切换为一行工具行，轨道会用短内容替换长内容，导致整个轨道高度大幅下降。这是底部锚定布局下最严重的收缩来源。

```typescript
// 问题代码
// live 阶段只展示当前 phase，阶段切换会替换已有内容
const timelineOpen = timelineMode && !isLive;

// ...
if (phase.kind === 'thinking' && !allThinking) {
    // 渲染 thinking 文本
}
```

**修复**：`ActivitySegment` 在 live 状态下改为渲染“到当前为止的完整执行时间线”，按照执行顺序展示所有 phase，live phase 始终追加在末尾。这样 live 轨道在回合中只增不减。同时新增 `holdOpen` prop：即使某个 segment 已经不再 live，只要所属消息仍在 streaming，就继续保持展开，直到回合结束再一次性折叠。手动点击 header/avatar 可以提前解除 hold。

```typescript
// 修复代码
// Held = laid out and growing: live, or waiting for the owning turn to end.
const held = isLive || (holdOpen && !holdDismissed);

// Turn over → fold back to the single row.
const wasHeldRef = useRef(held);
useEffect(() => {
    if (wasHeldRef.current && !held && !holdDismissed) setSelectedPhase(null);
    wasHeldRef.current = held;
}, [held]);

// ...

const timelineOpen = held || timelineMode;
const railOpen = timelineOpen || !!openPhase;

// 纯 thinking 段仍显示 caption，但 live phase 的 header 已是其 shimmering label
if (phase.kind === 'thinking' && !allThinking && !(isLive && i === lastPhaseIndex)) {
```

### 问题 3: 高度 floor 观察的是被 floor 撑住的外层盒子，而不是真实内容

**文件**: `src/hooks/useLiveHeightFloor.ts`, `src/components/ai-elements/message.tsx`

**问题**：第一次修复中，`useLiveHeightFloor` 直接观察被设置 `min-height` 的同一个元素。但这会形成“观察器盲区”：外层盒子已经被 floor 固定在一个高度，真实内容即使大幅收缩，外层盒子也不会报告高度下降。因此 floor 无法感知内部收缩，无法防止“长思考后接短工具行”时出现的大面积空白。

```typescript
// 问题代码
export function useLiveHeightFloor(
    ref: RefObject<HTMLElement | null>,
    live: boolean,
    options: { release?: 'ease' | 'instant' } = {},
): void {
    useLayoutEffect(() => {
        const el = ref.current;
        if (!el || !live) return;
        let floor = 0;
        const observer = new ResizeObserver(entries => {
            const entry = entries[entries.length - 1];
            if (!entry) return;
            const size =
                entry.borderBoxSize?.[0]?.blockSize ??
                el.getBoundingClientRect().height;
            if (size <= floor) return;
            floor = size;
            el.style.minHeight = `${floor}px`;
        });
        observer.observe(el);
        // ...
    }, [ref, live, release]);
}
```

**修复**：`useLiveHeightFloor` 改为额外接收 `contentRef`，观察真正随 children 变化的内容元素。外部需要分别提供 `bodyRef`（外层气泡，用于设置 `min-height`）和 `contentRef`（内部内容包装，用于观察真实高度）。同时，floor 的空白高度被限制为滚动容器视口的 40%，避免整屏空白。`MessageContent` 也新增 `contentRef` prop。

```typescript
// 修复代码
// ChatMessageCard.tsx
const liveBodyRef = useRef<HTMLDivElement>(null);
const liveContentRef = useRef<HTMLDivElement>(null);
useLiveHeightFloor(liveBodyRef, liveContentRef, isStreaming);

// message.tsx
export type MessageContentProps = HTMLAttributes<HTMLDivElement> & {
    isStreaming?: boolean;
    /** The bubble element itself (the box whose height the thread lays out). */
    bodyRef?: Ref<HTMLDivElement>;
    /** The inner wrapper that is exactly as tall as the children. */
    contentRef?: RefObject<HTMLDivElement>;
};

export const MessageContent = ({
    children,
    className,
    isStreaming = false,
    bodyRef,
    contentRef: externalContentRef,
    ...props
}: MessageContentProps) => {
    const ownContentRef = useRef<HTMLDivElement>(null);
    const contentRef = externalContentRef ?? ownContentRef;
    useTwemojiRenderer(contentRef, isStreaming);
    // ...
};
```

### 问题 4: 子代理卡片内部活动轨道收缩同样影响线程稳定

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：子代理卡片内部也有自己的 ActivitySegment。当子代理工作阶段切换时，卡片内部高度收缩，卡片坍缩，进而导致父线程产生跳动。第一版修复虽然给 scroll area 加了 floor，但同样观察的是被 floor 撑住的外层 scroll area，而不是内部内容。

```typescript
// 问题代码
const scrollAreaRef = useRef<HTMLDivElement>(null);
const stickToBottomRef = useRef(true);

// ...
useLiveHeightFloor(
    scrollAreaRef,
    isOpen && (isStreaming || asyncRunning),
    { release: 'instant' },
);
```

**修复**：为子代理 scroll area 增加独立的内容包装层 `scrollContentRef`，让 floor 观察真实内容高度；同时给 ActivitySegment 传入 `holdOpen`，保证子代理消息还在 streaming 时，即使当前 segment 不再 live，也继续展开到父消息结束。

```typescript
// 修复代码
const scrollAreaRef = useRef<HTMLDivElement>(null);
const stickToBottomRef = useRef(true);
const scrollContentRef = useRef<HTMLDivElement>(null);

useLiveHeightFloor(
    scrollAreaRef,
    scrollContentRef,
    isOpen && (isStreaming || asyncRunning),
    { release: 'instant' },
);

// ...
<ActivitySegment
    // ...
    isLive={subagentMessage.isStreaming && gi === groups.length - 1}
    holdOpen={subagentMessage.isStreaming || messageStreaming === true}
/>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b33357b1` | fix(chat): live tool activity no longer bounces the thread up and down |
| `8a2ff58b` | fix(chat): live tool activity never shrinks mid-turn, so a long thought no longer blanks or jumps the thread |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉跳动** | 高 | 工具阶段切换时，整个线程上下跳动，单次 phase swap 位移可达约 170px |
| **阅读中断** | 高 | 跳动导致读者丢失当前阅读位置；长思考后可能被甩回上一条消息 |
| **空白区域** | 中 | 长思考后接短工具行时，高水位 floor 可能保留过高的 `min-height`，产生大量空白 |
| **子代理卡片跳动** | 中 | 子代理活动轨道阶段切换导致卡片高度变化，间接推动父线程 |
| **无障碍/动效偏好** | 低 | 释放动画在未考虑 `prefers-reduced-motion` 前，可能对敏感用户造成困扰 |

## 经验教训

### 1. 底部锚定的流式界面必须保证实时区块单调增长

在底部锚定布局中，任何收缩都会转化为上方内容的可见位移。避免跳动的正确策略不是“限制跳动幅度”，而是让实时区块在活动期间只允许增长。`useLiveHeightFloor` 的 `min-height` 高水位机制是一个有效的底层兜底。

**行动项**: 对所有流式场景中的实时区块进行高度收缩审查，确认活动期间是否存在“先长后缩”的内容模式。

### 2. 观察器必须观察真实内容元素，而不是被约束/被 floor 的容器

`min-height`、`overflow`、缩放等都会影响元素自身的高度报告。`ResizeObserver` 如果观察被 `min-height` 固定的外层盒子，就永远无法感知内部内容的收缩。高度 floor 必须分离 `bodyRef` 和 `contentRef`：floor 写在 body 上，观察器观察 content。

**行动项**: 建立 `useLiveHeightFloor` 的 API 使用规范，强制调用方传入内容元素；在组件文档和代码 review checklist 中明确“不要观察被 floor 的元素”。

### 3. 视觉稳定性需要从内容模型和样式兜底两层同时解决

仅靠 floor 解决不了“长内容替换为短内容”造成的空白问题。必须在内容模型层消除大幅收缩：`ActivitySegment` 在 live 阶段从“只显示当前 phase”改为“显示完整执行时间线”，阶段切换只追加行，不替换行。`holdOpen` 进一步保证回合结束前不折叠，让整个回合只发生一次 settle。

**行动项**: 在后续实时活动组件的设计中，将“live 阶段只增不减”作为强制设计原则，并建立合成流测试来验证 `scrollHeight` 不减少。

### 4. 动效释放必须尊重用户偏好

`useLiveHeightFloor` 在回合结束后释放 `min-height` 时使用 240ms 缓动，但对于 `prefers-reduced-motion: reduce` 用户，需要立即释放。提交中已经处理了该偏好。

**行动项**: 新增无障碍回归测试，覆盖 reduced motion 模式下的高度释放行为。

## 预防措施

### 短期

- [ ] 增加合成流回归测试，验证 `scrollHeight` 在流式工具活动期间不减少
- [ ] 为 `ActivitySegment` 的 live timeline、`holdOpen` 和手动解除 hold 状态编写组件测试
- [ ] 人工回归“长思考 → Bash → 4 Reads”等长文本后接短工具行的空白屏场景
- [ ] 在 CI 中增加 `prefers-reduced-motion: reduce` 下的高度释放测试

### 长期

- [ ] 抽象通用 `useBottomAnchoredLiveRegion`，统一封装 `bodyRef`、`contentRef`、40% 视口安全上限和 reduced motion 行为
- [ ] 将 ActivitySegment 在 live 状态下“完整时间线、只追加不替换”作为设计系统规范
- [ ] 建立流式工具活动的 E2E 视觉回归，覆盖底部锚定稳定性
- [ ] 对实时活动组件的高度变化进行自动化度量，避免普通代码回归重新引入跳动

## 相关文档

- `src/hooks/useLiveHeightFloor.ts` - 流式区块高水位高度 floor hook
- `src/components/ChatMessageCard.tsx` - 流式消息卡片与 body/content ref 接入
- `src/components/ai-elements/message.tsx` - `MessageContent` 的 `bodyRef` / `contentRef` 暴露
- `src/components/ai-elements/activity-segment.tsx` - 活动轨道 live timeline 与 `holdOpen` 行为
- `src/components/ai-elements/task-tool.tsx` - 子代理卡片 scroll area floor 与 hold 行为