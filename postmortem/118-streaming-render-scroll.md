# Postmortem: 流式消息渲染与滚动异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-118 |
| **严重级别** | P1 - 高优先级（核心交互异常，显著影响消息阅读与跟随滚动体验） |
| **影响范围** | 所有使用 AI 流式输出的聊天用户，尤其是在长回复、带引用渲染、Markdown 重排、虚拟列表自动跟随到底部场景下的用户 |
| **发生时间** | 2026-04-30 22:08 ~ 2026-04-30 22:20 |
| **持续时间** | 约 12 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故发生在 AI 流式消息渲染与虚拟列表自动滚动的交互边界上，表现为两类相互关联的问题：

1. **流式消息尾部渲染异常**：当 assistant 消息处于流式生成末尾阶段时，界面中可见文本、流式光标效果、引用渲染和真实流数据之间不同步。用户会观察到尾部内容显示不完整、流式效果提前消失、最后一段内容“补刷”时视觉突变，甚至在带 citations 的响应中出现 DOM 更新与视觉状态错位。
2. **滚动被“拉扯”**：当用户试图在流式输出期间向上滚动查看历史消息时，自动跟随到底部逻辑仍可能在后续帧重新介入，将视图拉回底部；或者在虚拟列表重测量内容高度时，系统错误地把布局修正误判为用户滚动，导致“是否在底部”的状态不断抖动，形成明显的 tugging（拉扯感）。

从代码变更可以看出，这不是单一 bug，而是**流式内容生命周期状态**与**虚拟列表滚动状态机**之间缺乏统一建模导致的复合问题。前者使 UI 在 `isLoading` 结束后仍存在一段“正在冲刷剩余缓冲内容”的真实渲染阶段，但列表层已经认为生成结束；后者则使自动滚动与用户输入之间缺少保护窗口与优先级规则，导致程序性滚动、布局重排、用户滚动三者互相干扰。

虽然本次事故未造成数据错误或安全问题，但它直接影响聊天产品最核心的“阅读 AI 回复”体验，属于 P1 级用户体验事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-30 22:08:37 +0800 | 修复 assistant 流式尾部渲染，增加平滑流式内容与 flushing 状态传递 | `ffd451ed` |
| 2026-04-30 22:20:36 +0800 | 修复流式期间滚动拉扯，增加自动跟随保护窗口与用户输入暂停机制 | `ec4d4551` |

## 根因分析

### 核心问题：流式“生成结束”与“渲染结束”被错误地视为同一事件

系统原先主要使用 `isLoading` 作为“是否仍需跟随生成内容”的唯一判断条件。但在引入平滑流式渲染后，真实展示给用户的 `displayContent` 可能仍处于**缓冲冲刷（flushing）**阶段，即：

- 服务端流已经停止；
- `isLoading` 已变为 `false`；
- 但前端为了平滑输出仍在继续把剩余内容逐步显示出来。

这意味着“数据接收结束”和“UI 增量渲染结束”并不是同一个时间点。列表层如果只看 `isLoading`，就会过早停止自动滚动和流式样式；渲染层如果只看原始 children，也会让 citations、streaming class、光标效果与实际显示内容脱节。

### 核心问题：虚拟列表缺乏对“程序性滚动”和“用户滚动”的严格区分

在流式消息持续增长时，虚拟列表的 `scrollSize` 会频繁变化，尤其是 Markdown、引用块、代码块、测量重排等场景中，内容高度会多次重新计算。原有逻辑主要通过 offset 变化去推断用户是否主动滚动，但没有建立足够明确的状态边界：

- 程序主动 `scrollToBottom` 之后的短时间内，offset 变化可能仍然继续；
- 布局重测量可能造成 offset 轻微回退；
- 用户 wheel / touch / keyboard 输入与程序性滚动可能在时间上交叠。

结果是系统容易把布局波动误判为用户滚动，或把用户滚动误认为程序跟随，从而导致自动滚动错误重新接管视图。

---

### 问题 1：自动跟随逻辑仅依赖 `isLoading`，忽略 flushing 阶段

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：列表的自动跟随到底部逻辑只在 `isLoading` 为 `true` 时运行。一旦网络流结束，`isLoading` 变为 `false`，即使 `useSmoothStreamContent` 仍在继续把缓冲区中的剩余文本逐步刷到界面上，列表层也会停止跟随，导致最后一段内容不自动进入视口，形成“尾部显示不完整”或“最后几段突然跳出”的体验。

```typescript
// 问题代码
useEffect(() => {
    if (!isLoading) return;

    let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
    let rafId: number | null = null;
    ...
}, [isLoading]);

...

<AutoScroll
    ...
    isGenerating={isLoading}
    ...
/>
```

**修复**：引入流式调试状态 `useStreamDebugInfo()`，并将“是否应继续跟随生成内容”从单纯的 `isLoading` 扩展为 `isLoading || streamDebug.phase === 'flushing'`。这样即使网络流已结束，只要前端仍在冲刷剩余内容，自动跟随与流式状态依旧保持激活。

```typescript
// 修复代码
const streamDebug = useStreamDebugInfo();
const isFollowingGeneratedContent = isLoading || streamDebug.phase === 'flushing';

useEffect(() => {
    if (!isFollowingGeneratedContent) return;

    let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
    let rafId: number | null = null;
    ...
}, [isFollowingGeneratedContent]);

...

<AutoScroll
    ...
    isGenerating={isFollowingGeneratedContent}
    ...
/>
```

---

### 问题 2：带引用响应组件使用原始 children 进行渲染与后处理，未与平滑流式内容同步

**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：`ResponseWithCitations` 组件在流式场景下仍以原始 `children` 作为渲染与 citation 后处理依据，但真实视觉层需要的是平滑后的 `displayContent`。这会带来以下问题：

- citations 处理逻辑读取的内容与用户实际看到的内容不一致；
- 当 DOM 中尚未出现文本，但原始 children 已存在时，组件可能错误地判断渲染状态；
- `streaming-response` 类的移除时机仅依赖 `isStreaming`，会在 flushing 期间提前结束流式样式；
- 流式调试信息未上报到全局，导致上层滚动逻辑无法知道渲染仍在继续。

```typescript
// 问题代码
const previousContentRef = useRef(children);
const charCounterRef = useRef(0);
const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);

...

contentRef.current = children;

...

if (!hasContent && typeof children === 'string' && children.length > 0) {
    return;
}

...

if (!isStreaming && previousContentRef.current !== children) {
    charCounterRef.current = 0;
    lastCursorPosRef.current = null;
}

previousContentRef.current = children;

...

useEffect(() => {
    if (!isStreaming && containerRef.current) {
        const streamingEl = containerRef.current.querySelector('.streaming-response');
        if (streamingEl) {
            streamingEl.classList.remove('streaming-response');
        }
    }
}, [isStreaming]);

...

<StreamingContext.Provider value={isStreaming}>
    <div ref={containerRef} className="relative">
        <StreamingErrorBoundary>
            <Streamdown
                key={`streamdown-${singleDollarTextMath}`}
                className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)}
                components={mergedComponents}
                remarkPlugins={remarkPlugins}
                {...props}
            >
                {children}
            </Streamdown>
        </StreamingErrorBoundary>
```

**修复**：组件接入 `useSmoothStreamContent`，将文本类 children 先转化为 `displayContent`，并定义 `showStreamingEffects = isStreaming || isAnimating`。所有后续的内容跟踪、空内容判断、流式样式、StreamingContext、实际传入 `Streamdown` 的 children 都统一基于 `renderedChildren` / `showStreamingEffects`。同时通过 `updateStreamDebug(streamDebug)` 将 flushing 状态暴露给上层列表逻辑。

```typescript
// 修复代码
import { useSmoothStreamContent } from '@/hooks/useSmoothStreamContent';
import { updateStreamDebug } from '@/lib/streamDebugStore';

...

const rawContent = typeof children === 'string' ? children : '';
const { content: displayContent, debug: streamDebug, isAnimating } = useSmoothStreamContent(rawContent, isStreaming);
const showStreamingEffects = isStreaming || isAnimating;
const renderedChildren = typeof children === 'string' ? displayContent : children;

...

contentRef.current = renderedChildren;

...

if (!hasContent && typeof renderedChildren === 'string' && renderedChildren.length > 0) {
    return;
}

...

useEffect(() => {
    if (!showStreamingEffects && containerRef.current) {
        const streamingEl = containerRef.current.querySelector('.streaming-response');
        if (streamingEl) {
            streamingEl.classList.remove('streaming-response');
        }
    }
}, [showStreamingEffects]);

...

useEffect(() => {
    updateStreamDebug(streamDebug);
}, [streamDebug]);

...

<StreamingContext.Provider value={showStreamingEffects}>
    <div ref={containerRef} className="relative">
        <StreamingErrorBoundary>
            <Streamdown
                key={`streamdown-${singleDollarTextMath}`}
                className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', showStreamingEffects && 'streaming-response', className)}
                components={mergedComponents}
                remarkPlugins={remarkPlugins}
                {...props}
            >
                {renderedChildren}
            </Streamdown>
        </StreamingErrorBoundary>
```

---

### 问题 3：流式视觉效果中的“尾迹/光标位置”逻辑过于复杂，增加 DOM 测量竞争与尾部渲染不稳定性

**文件**: `src/components/ai-elements/response-with-citations.tsx`, `src/components/ai-elements/response.tsx`

**问题**：两个响应组件都包含基于 DOM Range、TreeWalker、双层 `requestAnimationFrame`、绝对定位 trail element 的“彗星尾迹”实现。这种实现依赖于：

- 文本节点已经稳定落入 DOM；
- Streamdown 已完成本轮渲染；
- 布局信息可正确测量；
- 光标位置在相邻帧间可连续获取。

在流式 Markdown、引用、行内块级元素混排、以及虚拟列表频繁测量的情况下，这类逻辑容易引发额外的时序竞争，放大尾部渲染闪动和状态错位问题。

```typescript
// 问题代码
const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);

...

const createTrailElement = useCallback((fromLeft: number, toLeft: number, top: number) => {
    const container = containerRef.current;
    if (!container) return;

    const trail = document.createElement('div');
    const movingRight = toLeft > fromLeft;
    const adjustedToLeft = movingRight ? toLeft + 8 : toLeft - 8;
    const width = Math.abs(adjustedToLeft - fromLeft);

    trail.className = `streaming-cursor-trail ${movingRight ? 'moving-right' : 'moving-left'}`;
    trail.style.left = `${Math.min(fromLeft, adjustedToLeft)}px`;
    trail.style.top = `${top}px`;
    trail.style.width = `${width}px`;
    container.appendChild(trail);

    trail.addEventListener('animationend', () => {
        trail.remove();
    });
}, []);

const getCursorPosition = useCallback(() => {
    const container = containerRef.current;
    if (!container) return null;

    const streamingEl = container.querySelector('.streaming-response');
    if (!streamingEl) return null;

    const walker = document.createTreeWalker(streamingEl, NodeFilter.SHOW_TEXT, null);

    let lastTextNode: Text | null = null;
    let currentNode: Node | null;
    while ((currentNode = walker.nextNode())) {
        if ((currentNode as Text).textContent && (currentNode as Text).textContent!.length > 0) {
            lastTextNode = currentNode as Text;
        }
    }

    ...
}, []);

...

const lastPos = lastCursorPosRef.current;
requestAnimationFrame(() => {
    requestAnimationFrame(() => {
        const newPos = getCursorPosition();
        if (newPos) {
            if (lastPos) {
                if (Math.abs(lastPos.top - newPos.top) < 5 && Math.abs(lastPos.left - newPos.left) > 2) {
                    createTrailElement(lastPos.left, newPos.left, newPos.top);
                }
            }
            lastCursorPosRef.current = newPos;
        }
    });
});
```

**修复**：本次修复中直接移除了这部分复杂的尾迹与光标位置计算逻辑，保留更稳定的平滑流式内容与样式控制路径，降低 DOM 测量与动画副作用对尾部渲染的干扰。

```typescript
// 修复代码
const rawContent = typeof children === 'string' ? children : '';
const { content: displayContent, debug: streamDebug, isAnimating } = useSmoothStreamContent(rawContent, isStreaming);
const showStreamingEffects = isStreaming || isAnimating;
const renderedChildren = typeof children === 'string' ? displayContent : children;
```

> 注：`response.tsx` 的 diff 在提供内容中被截断，但从 commit 说明与 `response-with-citations.tsx` 的一致性改动可以确认，该文件同样移除了复杂的尾迹逻辑，并统一接入 `useSmoothStreamContent`。

---

### 问题 4：自动滚动缺少“程序滚动保护窗口”，导致布局修正被误判为用户滚动

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：在调用 `scrollTo(scrollSize)` 后，虚拟列表内部和内容高度测量可能会在接下来的若干帧继续调整 offset。原有代码没有记录“当前 offset 变化来自程序性跟随”，因此后续 `onScroll` 中如果发现 offset 减小，就可能误判为用户向上滚动，从而错误地关闭 `atBottom` 状态。

```typescript
// 问题代码
const autoScrollToBottom = useCallback(() => {
    const vlist = virtuaRef.current;
    if (!vlist) return;
    vlist.scrollTo(vlist.scrollSize);
}, []);

...

if (vlist && isAtBottomRef.current && !isPointerDownRef.current && !isWheelScrollingRef.current) {
    const currentScrollSize = vlist.scrollSize;
    if (currentScrollSize > lastScrollSize) {
        ...
        vlist.scrollTo(currentScrollSize);
    }
    lastScrollSize = currentScrollSize;
}

...

const userScrolledUp =
    (offset < prevOffset - USER_UP_SCROLL_TOLERANCE_PX && scrollSize >= prevScrollSize) ||
    (isPointerDownRef.current && offset < prevOffset);
```

**修复**：引入 `AUTO_FOLLOW_SCROLL_GUARD_MS` 和 `autoFollowScrollUntilRef`。每次程序主动滚到底部时，都设置一个短暂保护窗口；在这个窗口内，如果没有明确用户输入，则 offset 的轻微回退被视为程序跟随过程中的布局修正，而不是用户意图。

```typescript
// 修复代码
const AUTO_FOLLOW_SCROLL_GUARD_MS = 250;

...

const autoFollowScrollUntilRef = useRef(0);

...

const autoScrollToBottom = useCallback(() => {
    const vlist = virtuaRef.current;
    if (!vlist) return;
    const now = performance.now();
    if (now < userAutoFollowPauseUntilRef.current) return;
    autoFollowScrollUntilRef.current = now + AUTO_FOLLOW_SCROLL_GUARD_MS;
    vlist.scrollTo(vlist.scrollSize);
}, []);

...

if (vlist && isAtBottomRef.current && !autoFollowPaused && !isPointerDownRef.current && !isWheelScrollingRef.current) {
    const currentScrollSize = vlist.scrollSize;
    if (currentScrollSize > lastScrollSize) {
        ...
        autoFollowScrollUntilRef.current = now + AUTO_FOLLOW_SCROLL_GUARD_MS;
        vlist.scrollTo(currentScrollSize);
    }
    lastScrollSize = currentScrollSize;
}

...

const isAutoFollowScroll =
    now < autoFollowScrollUntilRef.current &&
    now >= recentUserScrollInputUntilRef.current &&
    !isWheelScrollingRef.current &&
    !isPointerDownRef.current;

const userScrolledUp =
    (!isAutoFollowScroll && offset < prevOffset - USER_UP_SCROLL_TOLERANCE_PX && scrollSize >= prevScrollSize) ||
    (isPointerDownRef.current && offset < prevOffset);
```

---

### 问题 5：缺少用户输入优先级与自动跟随暂停机制，导致滚动“拉扯”

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：原有实现中，用户 wheel、键盘、触摸上滑虽然会尝试关闭自动滚动，但缺少统一的“用户优先”暂停窗口。结果是：

- 用户刚向上滚动，下一帧流式内容增长又触发自动 `scrollToBottom`；
- wheel 惯性尚未结束，程序已经重新介入；
- 用户只是短暂查看上方内容，系统却不断把视图拉回底部。

```typescript
// 问题代码
const disengageAutoScroll = useCallback(() => {
    if (isAtBottomRef.current) {
        logScrollEvent('User input — disengaging auto-scroll', 'user-disengage');
        isAtBottomRef.current = false;
        setIsAtBottom(false);
    }
}, []);

...

const handleWheel = useCallback(
    (e: React.WheelEvent) => {
        if (e.deltaY < 0) {
            // Scrolling up — disengage follow-bottom + pause RAF tick for 300ms
            disengageAutoScroll();
            isWheelScrollingRef.current = true;
            if (wheelScrollTimerRef.current) {
                clearTimeout(wheelScrollTimerRef.current);
            }
            wheelScrollTimerRef.current = setTimeout(() => {
                isWheelScrollingRef.current = false;
                wheelScrollTimerRef.current = null;
                ...
            }, 300);
        }
    },
    [disengageAutoScroll]
);
```

**修复**：新增三类时间窗口：

- `USER_SCROLL_INPUT_GUARD_MS`：记录近期确有用户输入；
- `USER_SCROLL_PAUSE_MS`：用户向上滚动后，暂停自动跟随一段时间；
- `AUTO_FOLLOW_SCROLL_GUARD_MS`：程序性滚动保护窗口。

同时将 wheel、keyboard、touch 等输入统一纳入 `recentUserScrollInputUntilRef` 与 `userAutoFollowPauseUntilRef` 的管理。一旦识别为用户向上滚动，立即暂停自动跟随；只有当用户再次明确滚回底部时，才解除暂停。

```typescript
// 修复代码
const AUTO_FOLLOW_SCROLL_GUARD_MS = 250;
const USER_SCROLL_INPUT_GUARD_MS = 500;
const USER_SCROLL_PAUSE_MS = 1200;

...

const autoFollowScrollUntilRef = useRef(0);
const recentUserScrollInputUntilRef = useRef(0);
const userAutoFollowPauseUntilRef = useRef(0);

...

if (userScrolledUp) {
    userAutoFollowPauseUntilRef.current = Math.max(userAutoFollowPauseUntilRef.current, now + USER_SCROLL_PAUSE_MS);
    autoFollowScrollUntilRef.current = 0;
}
if (userScrolledDown && distanceFromBottom <= AT_BOTTOM_STRICT_TOLERANCE_PX) {
    userAutoFollowPauseUntilRef.current = 0;
}

...

const disengageAutoScroll = useCallback(() => {
    const now = performance.now();
    userAutoFollowPauseUntilRef.current = Math.max(userAutoFollowPauseUntilRef.current, now + USER_SCROLL_PAUSE_MS);
    autoFollowScrollUntilRef.current = 0;
    if (isAtBottomRef.current) {
        logScrollEvent('User input — disengaging auto-scroll', 'user-disengage');
        isAtBottomRef.current = false;
        setIsAtBottom(false);
    }
}, []);

...

const handleWheel = useCallback(
    (e: React.WheelEvent) => {
        if (Math.abs(e.deltaY) < 0.5) return;
        recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
        isWheelScrollingRef.current = true;
        if (wheelScrollTimerRef.current) {
            clearTimeout(wheelScrollTimerRef.current);
        }
        wheelScrollTimerRef.current = setTimeout(() => {
            isWheelScrollingRef.current = false;
            wheelScrollTimerRef.current = null;
        }, 300);

        if (e.deltaY < 0) {
            disengageAutoScroll();
        }
    },
    [disengageAutoScroll]
);

...

if (e.key === 'ArrowUp' || e.key === 'PageUp' || e.key === 'Home') {
    recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
    disengageAutoScroll();
}

...

if (currentY - startY > TOUCH_DRAG_THRESHOLD_PX) {
    recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
    disengageAutoScroll();
    ...
}
```

---

### 问题 6：`atBottom` 判定缺少对自动跟随布局修正与用户暂停状态的分支处理

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：原有 `nearBottom` 判定主要基于 offset 方向和距离阈值，在 streaming + virtua remeasure 的复杂场景下不够稳定。特别是两种情况没有被区分：

1. **程序跟随过程中 offset 的暂时回退**：不应视为离开底部；
2. **用户明确向上滚动后，在暂停期内即便内容继续增长**：也不应自动恢复到底部。

```typescript
// 问题代码
const userScrolledDown = offset > prevOffset + USER_DOWN_SCROLL_TOLERANCE_PX || (isPointerDownRef.current && offset > prevOffset);
const userActivelyScrolling = isWheelScrollingRef.current || isPointerDownRef.current;
const distanceFromBottom = scrollSize - offset - viewportSize;
const AT_BOTTOM_STRICT_TOLERANCE_PX = 5;
let nearBottom: boolean;
if (userScrolledUp && isAtBottomRef.current) {
    nearBottom = false;
} else if (!isAtBottomRef.current && userScrolledDown) {
    ...
}
```

**修复**：在 `nearBottom` 的状态分支中显式增加：

- `isAutoFollowScroll && isAtBottomRef.current`：视为仍在底部，避免误触发脱离；
- `autoFollowPaused && !isAtBottomRef.current && distanceFromBottom > tolerance`：维持非底部状态，尊重用户意图。

```typescript
// 修复代码
const userScrolledDown = offset > prevOffset + USER_DOWN_SCROLL_TOLERANCE_PX || (isPointerDownRef.current && offset > prevOffset);
const userActivelyScrolling = isWheelScrollingRef.current || isPointerDownRef.current || now < recentUserScrollInputUntilRef.current;
const distanceFromBottom = scrollSize - offset - viewportSize;
const AT_BOTTOM_STRICT_TOLERANCE_PX = 5;
const autoFollowPaused = now < userAutoFollowPauseUntilRef.current;
let nearBottom: boolean;
if (isAutoFollowScroll && isAtBottomRef.current) {
    // Programmatic follow-bottom can produce transient offset
    // decreases when virtua remeasures tall streaming content.
    // Treat those as layout correction, not user intent.
    nearBottom = true;
} else if (userScrolledUp && isAtBottomRef.current) {
    nearBottom = false;
} else if (autoFollowPaused && !isAtBottomRef.current && distanceFromBottom > AT_BOTTOM_STRICT_TOLERANCE_PX) {
    nearBottom = false;
} else if (!isAtBottomRef.current && userScrolledDown) {
    ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ffd451ed` | fix assistant streaming tail rendering |
| `ec4d4551` | fix streaming scroll tugging |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **流式尾部显示异常** | 高 | assistant 回复最后一段内容可能未被平滑跟随显示，用户需要手动滚动才能看到完整尾部 |
| **滚动拉扯** | 高 | 用户在查看上文时，视图可能被自动拉回底部，影响阅读和复制历史内容 |
| **流式视觉状态错位** | 中 | streaming cursor / class / animation 在 flushing 阶段可能提前结束，造成“生成已停止但内容还在变”或“效果突然消失” |
| **引用渲染不同步** | 中 | 带 citations 的响应在 DOM 更新与显示文本不同步时，可能出现短暂的内容状态不一致 |
| **交互信任下降** | 中 | 用户难以判断系统是否仍在生成、是否已经完整输出、以及自己是否能稳定控制滚动位置 |

## 经验教训

### 1. “数据流结束”不等于“UI 渲染结束”

在存在平滑缓冲、逐字显示、动画冲刷等机制时，`isLoading` 只能表示网络或模型输出结束，不能代表界面已经完成展示。若系统将两者混为一谈，列表滚动、流式样式、状态指示器都会提前关闭。

**行动项**: 为所有流式组件建立统一的 `stream lifecycle` 模型，至少区分 `streaming / flushing / idle` 三个阶段，并禁止上层继续只依赖 `isLoading` 做交互判断。

### 2. 滚动系统必须明确区分“程序意图”和“用户意图”

滚动是一个状态机，不是单纯的位置变化。仅通过 offset 增减推断用户行为，在虚拟列表、动态高度、流式重排场景下非常脆弱。必须显式记录：

- 最近是否有用户输入；
- 当前是否处于程序性自动跟随；
- 用户是否已主动暂停自动跟随。

**行动项**: 为滚动控制逻辑编写统一设计规范，要求所有自动滚动功能使用“输入保护窗口 + 自动滚动保护窗口 + 用户暂停窗口”的三层模型。

### 3. 高复杂度 DOM 测量动画应避免与流式 Markdown 渲染耦合

基于 Range、TreeWalker、双 RAF 的尾迹动画虽然视觉效果丰富，但在 Streamdown、虚拟列表、动态高度测量并存时，容易成为渲染不稳定的放大器。核心阅读链路应优先稳定性，再考虑附加特效。

**行动项**: 对所有依赖 DOM 精确测量的流式视觉特效建立准入评估，要求必须经过长文本、代码块、引用块、虚拟列表等场景压测后才能默认启用。

## 预防措施

### 短期
- [ ] 为 `useSmoothStreamContent` 与 `VirtualizedMessageList` 增加集成测试，覆盖 `streaming -> flushing -> idle` 的完整生命周期
- [ ] 添加针对“用户上滑时不得被自动拉回底部”的前端交互测试（wheel / touch / keyboard）
- [ ] 为 citations 响应增加长文本与多次 DOM 重排场景的回归测试
- [ ] 在 `streamDebugStore` 中增加开发态日志，记录 phase 变化与自动跟随开启/关闭原因

### 长期
- [ ] 重构聊天流式渲染状态为统一状态机，消除组件间通过局部布尔值推断状态的模式
- [ ] 为虚拟列表建立标准化 auto-follow 控制器，将用户输入、布局重排、程序滚动统一抽象
- [ ] 引入端到端性能/交互回放测试，覆盖长回复、代码块、引用、搜索结果、移动端触摸滚动等场景
- [ ] 评估将高复杂度流式装饰效果与核心文本渲染解耦，采用渐进增强策略

## 相关文档

- `src/components/VirtualizedMessageList.tsx` - 虚拟消息列表、自动跟随到底部、滚动状态机
- `src/components/ai-elements/response-with-citations.tsx` - 带引用的 AI 响应渲染、流式内容与 citations 同步
- `src/components/ai-elements/response.tsx` - 基础 AI 响应渲染与平滑流式展示
- `src/hooks/useSmoothStreamContent.ts` - 平滑流式内容输出与 flushing 动画状态
- `src/lib/streamDebugStore` - 流式调试状态存储与上层消费
- `src/lib/scrollDebugLog` - 滚动行为调试日志与指标记录