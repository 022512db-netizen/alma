# Postmortem: 聊天流式渐显动画异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-128 |
| **严重级别** | P2 - 高影响（核心交互异常，影响流式阅读体验与界面稳定性） |
| **影响范围** | 所有查看或接收助手流式输出的用户，尤其是包含 Markdown、引用、代码块、数学公式及线程切换/消息重挂载场景下的聊天消息 |
| **发生时间** | 2026-05-10 ~ 2026-05-11 |
| **持续时间** | 约 5 小时 4 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

本次事故发生在聊天消息的“流式渐显（streaming fade）”渲染链路中，问题集中出现在助手消息从“正在流式生成”切换到“生成完成”以及消息在列表虚拟化、线程切换、组件重挂载时的渲染一致性上。

用户可见表现包括：

1. **已完成消息重复播放渐显动画**：消息明明已经生成完成，但在重新进入线程、列表重渲染或组件重挂载后，段落/文字再次从头淡入；
2. **流式过程不平滑**：文本呈现节奏不稳定，可能出现突兀跳字、动画回放、尾部收束不自然；
3. **完成态渲染模式错误**：完成消息仍走 streaming 渲染路径，或 streaming 与 static 模式切换时导致 Streamdown 重建块树，产生可见闪烁/段落重放；
4. **代码块和 Markdown 特殊结构动画异常**：代码高亮异步替换、链接未完整闭合、单词边界切片不合理时，会出现局部重复淡入、布局抖动或内容“半截显示”；
5. **悬浮工具栏干扰流式阅读**：助手消息在 streaming 期间仍可能显示 hover toolbar / portal，造成视觉噪声和交互干扰；
6. **滚动跟随不足**：流式文本平滑器在结束后仍有短暂尾部刷新，但滚动跟随过早停止，导致底部消息未被持续跟随，出现视口“掉队”。

该问题不涉及数据错误或安全泄漏，但显著影响聊天主路径的可读性、完成态稳定性和整体产品质感，因此评定为 **P2**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-10 23:41 | 修复完成消息错误使用流式渲染模式 | `46653072` |
| 2026-05-11 01:39 | 修复渐显动画回放、平滑尾部与滚动跟随问题 | `22c862ed` |
| 2026-05-11 01:46 | 修复流式完成后重挂载仍触发段落重放 | `9378957c` |
| 2026-05-11 03:39 | 重构助手消息渐显实现，改进 hover toolbar 行为 | `4e20e87b` |
| 2026-05-11 04:45 | 稳定代码块/Markdown 边界渐显，避免不完整 token 动画 | `fe2434dd` |

## 根因分析

本次事故不是单点缺陷，而是由**渲染模式选择、动画注入方式、流式文本平滑策略、虚拟列表滚动时序、异步代码高亮替换**多个子系统之间的耦合共同引起。

核心根因可以概括为：

- **“是否在流式中”与“是否应该保留流式渲染结构”被混为一谈**；
- **完成消息、历史消息、当前会话内刚完成的消息，没有被明确区分为不同生命周期状态**；
- **动画通过 React children 包装实现，导致增量流式更新时 DOM reconciliation 不稳定，已有内容被重新挂载**；
- **流式平滑器只按字符切片，没有对词边界、Markdown 链接闭合、代码 token 边界做保护**；
- **滚动跟随时长小于流式尾部动画/flush 时长，导致视觉完成与滚动完成不同步**；
- **代码块属于异步高亮替换区域，不应沿用普通 Markdown 文本的统一 fade 策略**。

下面按问题拆解。

---

### 问题 1: 完成消息仍按流式模式渲染，导致已完成内容表现异常

**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：组件直接根据 `isStreaming` 决定 `Streamdown` 的 `mode`。这在“消息已完成但组件仍处于需要稳定展示的生命周期”中不够精细，导致完成消息可能继续沿用不合适的 streaming 路径，或者在状态切换时触发不必要的整块重解析/动画表现异常。

```typescript
// 问题代码
const rawContent = typeof props.children === 'string' ? props.children : '';
const streamdownMode = isStreaming ? 'streaming' : 'static';
```

```typescript
// 问题代码
const rawContent = typeof children === 'string' ? children : '';
const renderedChildren = typeof children === 'string' ? rawContent : children;
const streamdownMode = isStreaming ? 'streaming' : 'static';
```

**修复**：首先引入明确的渲染模式变量，在完成态使用 `static`，避免已完成消息沿用 streaming 渲染；后续修复中进一步把“是否曾在本次挂载期间流式过”抽象出来，避免在完成瞬间切模式导致块树替换。

```typescript
// 修复代码
const rawContent = typeof props.children === 'string' ? props.children : '';
const streamdownMode = isStreaming ? 'streaming' : 'static';
...
<Streamdown
    {...props}
    mode={streamdownMode}
    children={rawContent}
/>
```

```typescript
// 修复代码
const rawContent = typeof children === 'string' ? children : '';
const renderedChildren = typeof children === 'string' ? rawContent : children;
const streamdownMode = isStreaming ? 'streaming' : 'static';
...
<Streamdown
    remarkPlugins={remarkPlugins}
    rehypePlugins={rehypePlugins}
    {...props}
    mode={streamdownMode}
>
    {renderedChildren}
</Streamdown>
```

**根因分析**：这里的设计默认把“正在生成”和“渲染结构应该采用增量流式模式”视为同一概念。但实际上至少存在三种状态：

1. 历史完成消息：应立即 `static`；
2. 当前正在流式消息：应 `streaming`；
3. 当前会话中刚刚流式完成的消息：为了保持 DOM 稳定，短时间内仍需保留 streaming 结构。

缺乏这一区分，是后续一系列“重放、回闪、段落重渲染”问题的起点。

---

### 问题 2: 流式结束后立即切换到 static，触发 Streamdown 块树替换并导致段落重放

**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：在第二轮修复中，代码使用 `showStreamingEffects` 来决定 `streamdownMode`。但 `showStreamingEffects` 表示“是否展示动画效果”，并不等价于“是否保留 streaming 渲染树”。当 streaming 完成、动画延迟结束时，如果直接切回 `static`，Streamdown 会从 block-level streaming tree 切成 full-document static tree，已有段落可能被替换、重挂载，造成“完成后又淡入一遍”的视觉回放。

```typescript
// 问题代码
const showStreamingEffects = useDelayedAnimated(isStreaming || isAnimating);
const streamdownMode = showStreamingEffects ? 'streaming' : 'static';
```

**修复**：改为根据 `smootherEnabledRef.current` 决定 mode，即一条消息只要在当前挂载周期内曾启用过流式平滑，就持续保留 Streamdown 的 streaming path；而历史消息初次挂载时仍然使用 static，兼顾稳定性与线程打开时的真实高度恢复。

```typescript
// 修复代码
const showStreamingEffects = useDelayedAnimated(isStreaming || isAnimating);
const streamdownMode = smootherEnabledRef.current ? 'streaming' : 'static';
```

并配套补充说明：

```typescript
// 修复代码
// Keep Streamdown's transition-based streaming path for messages that
// streamed in this mounted session. Switching a live message to static
// after completion replaces Streamdown's block tree with a full-document
// tree, which can visibly replay a paragraph. History messages that
// mount already completed still use static so thread-open height restore
// sees the real content height immediately.
```

**根因分析**：这是一个**生命周期状态建模错误**。动画状态与结构状态不应该共用一个布尔值。前者控制 CSS/视觉效果，后者控制组件树和 reconciliation 策略。如果混用，UI 在“动画结束”的那一刻会发生结构替换，用户看到的就不是“动画停止”，而是“内容重新播放”。

---

### 问题 3: 使用 React 组件覆盖注入 fade span，导致增量更新时已有文本重复挂载

**文件**: `src/components/ai-elements/fadeText.tsx`  
**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：最初的渐显实现通过 Streamdown `components` 覆盖，在 React children 层递归拆词并包裹 `<span class="alma-fade-word">`。这种方式在流式文本持续增长时，React 子树会频繁重建；即使使用位置 key，也仍可能在 Markdown 结构变化、重新解析或块级替换时触发已有文本节点重挂载，从而导致旧内容再次执行 fade 动画。

```typescript
// 问题代码
const makeFader = (Tag: FadeTag): FC<any> => {
    const Component: FC<any> = ({ children, ...rest }) => {
        const TagAny = Tag as any;
        return <TagAny {...rest}>{fadeWalk(children)}</TagAny>;
    };
    Component.displayName = `Fade(${Tag})`;
    return Component;
};

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const fadeComponents: Record<FadeTag, FC<any>> = Object.fromEntries(FADE_TAGS.map(t => [t, makeFader(t)])) as Record<FadeTag, FC<any>>;
```

以及在响应组件中直接混入：

```typescript
// 问题代码
const mergedComponents = useMemo(
    () => ({
        a: ExternalLink,
        code: AsyncCode,
        // Word-level fade wrappers are inert unless `.streaming-response`
        // is present, so completed/static messages do not animate.
        ...fadeComponents,
        ...components,
    }),
    [components]
);
```

**修复**：将动画注入从 React children 层迁移到 rehype AST 处理阶段，通过 `rehypeStreamAnimated` 在 Markdown/HAST 树中只对文本节点做 span 包装。这样 Streamdown 的块级 memoization 可以保持稳定，完成块不再因 React 子树重建而重放动画。

```typescript
// 修复代码
export function rehypeStreamAnimated() {
    return (tree: Root) => {
        walkElements(tree);
    };
}
```

在组件中改为通过 `rehypePlugins` 注入：

```typescript
// 修复代码
const rehypePlugins = useMemo(
    () =>
        [...Object.values(defaultRehypePlugins), ...(shouldUseFadePlugin ? [rehypeStreamAnimated] : [])] as Parameters<
            typeof Streamdown
        >[0]['rehypePlugins'],
    [shouldUseFadePlugin]
);
```

并移除 `fadeComponents` 的组件级覆盖。

**根因分析**：动画逻辑被放在了错误的抽象层。  
React children 包装适合静态转换，不适合“文本不断增长、Markdown 不断重解析”的流式场景。正确做法应当尽量靠近 markdown parse/render pipeline 的 AST 阶段，让下游渲染器以稳定的块为单位复用 DOM，而不是在 React 层每次重新走整棵 children 树。

---

### 问题 4: 流式平滑器没有区分历史消息、尾部 flush 与布局恢复需求

**文件**: `src/hooks/useSmoothStreamContent.ts`  
**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：`useSmoothStreamContent` 初始设计默认总是缓冲和渐进显示内容。这个策略适用于正在流式生成的消息，但不适用于历史完成消息或线程重新打开场景：此时如果仍然使用缓冲态内容，列表高度恢复会基于“尚未完全展开的内容”，导致消息高度估计偏低、渲染完成后再跳变。

原始 hook 接口也没有提供“关闭平滑”或“停止时立即展示最终内容”的能力。

```typescript
// 问题代码
export function useSmoothStreamContent(content: string, streaming: boolean): SmoothStreamResult {
```

**修复**：为 hook 增加 `SmoothStreamOptions`，支持：

- `enabled?: boolean`：可对历史/完成消息禁用平滑器，直接返回真实内容；
- `flushOnStop?: 'smooth' | 'immediate'`：流式结束后可选择平滑尾部或立即同步到最终内容。

```typescript
// 修复代码
export interface SmoothStreamOptions {
    /**
     * When disabled, the hook returns `content` directly and syncs internal
     * state back to it. Use this for completed/history messages so scroll
     * restoration always sees the real rendered height.
     */
    enabled?: boolean;
    /**
     * `smooth` preserves the old short tail animation after streaming ends.
     * `immediate` reveals the final content synchronously when streaming stops.
     */
    flushOnStop?: 'smooth' | 'immediate';
}

export function useSmoothStreamContent(content: string, streaming: boolean, options: SmoothStreamOptions = {}): SmoothStreamResult {
    const enabled = options.enabled ?? true;
    const flushOnStop = options.flushOnStop ?? 'smooth';
    const shouldBufferContent = enabled && (streaming || flushOnStop === 'smooth');
    const effectiveStreaming = enabled && streaming;
```

调用方同步引入“是否曾启用 smoother”的概念：

```typescript
// 修复代码
const smootherEnabledRef = useRef(isStreaming);
if (isStreaming) smootherEnabledRef.current = true;

const {
    content: displayContent,
    debug: streamDebug,
    isAnimating,
} = useSmoothStreamContent(rawContent, isStreaming, {
    enabled: smootherEnabledRef.current,
    flushOnStop: 'smooth',
});
```

**根因分析**：平滑器最初只针对“直播流”优化，没有把“历史回放”“线程重进”“虚拟列表高度恢复”视为同等重要的约束条件。渲染正确性不仅是视觉问题，也影响 scroll restore、message measurement 和 virtualization 行为。缺少运行模式参数，导致一个 hook 被错误地用于多种互斥场景。

---

### 问题 5: 滚动跟随提前结束，无法覆盖流式平滑尾部动画

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：虚拟列表在流式结束后只额外维持 600ms 的跟随时间，但文本平滑器和 fade 动画的尾部收束可能超过这个时长。结果是消息最后一段仍在更新，滚动跟随已经停止，用户在底部阅读时会看到视口没有持续贴底，形成“生成结束时页面突然不跟了”的体验断裂。

```typescript
// 问题代码
const SETTLE_AFTER_FOLLOW_MS = 600;
```

**修复**：将尾部保持时间提升到 4500ms，并在注释中明确这是为了覆盖 smoother 的短尾 flush 和 word fade 生命周期；同时保留用户主动滚动时立即脱离跟随的保护逻辑。

```typescript
// 修复代码
// Keep following after isLoading flips false long enough for the
// streaming text smoother's short tail flush and word fade to finish.
// User input still disengages immediately via the guards below.
const SETTLE_AFTER_FOLLOW_MS = 4500;
```

**根因分析**：这是典型的**跨组件时序不一致**。  
消息渲染层认为“流式已结束，但动画还有尾巴”；列表层则认为“isLoading=false 即几乎可以停止跟随”。缺少统一的“视觉完成”定义，导致两个系统基于不同终止条件工作。

---

### 问题 6: 流式消息期间仍显示 hover toolbar / portal，干扰主要阅读路径

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：助手最后一条消息在 streaming 时，hover toolbar、usage detail、memory popover 等辅助 UI 仍可能显示或残留。这些 UI 一方面会分散用户注意力，另一方面在消息高度和 hover 状态变化过程中也可能带来额外闪动。

```typescript
// 问题代码
const messageIsStreaming = isLoading && isLastMessage && message.message.role === 'assistant';
```

以及原有渲染逻辑未对 streaming 状态进行完整屏蔽：

```typescript
// 问题代码
className={`px-2 ${isUser ? 'flex items-end justify-end' : ''} transition-opacity duration-150 ${
    menuOpen || memoryPopoverVisible ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none group-hover/message:opacity-100'
}`}
...
<div className={cn('pointer-events-auto flex items-center gap-1 text-muted-foreground', memoryPopoverVisible && 'memory-popover-open')}>
```

```typescript
// 问题代码
{usageDetailPortal}
{memoryDetailPortal}
```

**修复**：新增 `showHoverToolbar = !messageIsStreaming`，并在 streaming 开始时主动关闭已展开的辅助 UI；同时 portal 与 pointer-events 受该状态统一控制。

```typescript
// 修复代码
const messageIsStreaming = isLoading && isLastMessage && message.message.role === 'assistant';
const showHoverToolbar = !messageIsStreaming;
```

```typescript
// 修复代码
useEffect(() => {
    if (!messageIsStreaming) return;
    setMenuOpen(false);
    setUsagePopoverPosition(null);
    setMemoryPopoverPosition(null);
    setMemoryPopoverVisible(false);
    setMemoryPopoverClosing(false);
}, [messageIsStreaming]);
```

```typescript
// 修复代码
className={`px-2 ${isUser ? 'flex items-end justify-end' : ''} transition-opacity duration-150 ${
    !showHoverToolbar
        ? 'opacity-0 pointer-events-none'
        : menuOpen || memoryPopoverVisible
          ? 'opacity-100 pointer-events-auto'
          : 'opacity-0 pointer-events-none group-hover/message:opacity-100'
}`}
```

```typescript
// 修复代码
<div
    className={cn(
        showHoverToolbar && 'pointer-events-auto',
        'flex items-center gap-1 text-muted-foreground',
        memoryPopoverVisible && 'memory-popover-open'
    )}
>
```

```typescript
// 修复代码
{showHoverToolbar && usageDetailPortal}
{showHoverToolbar && memoryDetailPortal}
```

**根因分析**：辅助交互元素没有纳入“流式消息是沉浸式阅读状态”的统一设计约束。虽然这不是导致重放的主因，但它放大了流式 UI 的不稳定感，使问题更容易被用户感知。

---

### 问题 7: 渐显实现没有排除代码块/数学/异步替换区域，导致重复动画和 DOM 干扰

**文件**: `src/components/ai-elements/fadeText.tsx`  
**文件**: `src/index.css`

**问题**：早期 fade 处理只针对少数标签白名单，后续又扩展动画 CSS 到代码相关节点。但代码块在 Alma 中存在异步 Shiki 高亮替换流程，若对 code/highlight span 统一施加动画，已渲染完成的代码可能在高亮替换后再次 fade，或者因嵌套 span 动画导致视觉抖动。

```css
/* 问题代码 */
.streaming-response .animate-fade-in,
.streaming-response .katex-html span,
.streaming-response span.line > span,
.streaming-response code:not(:has(span.line)) {
    opacity: 1;
    animation: almaWordFadeIn 1s ease-in-out;
}
```

```typescript
// 问题代码
const FADE_TAGS = new Set(['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'li', 'strong']);
...
const transformElement = (node: Element) => {
    if (!FADE_TAGS.has(node.tagName) || !node.children) return;
```

**修复**：在 AST 遍历中改为递归处理普通 markdown 文本元素，但显式跳过 `code`, `pre`, `script`, `style`, `svg`, `math`, `mjx-container` 以及已带 `animate-fade-in` 的节点；CSS 中也去除对代码行/内联 code 的统一动画选择器，仅保留普通 fade span 与 katex。

```typescript
// 修复代码
const SKIP_TAGS = new Set(['code', 'pre', 'script', 'style', 'svg', 'math', 'mjx-container']);

const hasClassName = (node: Element, className: string): boolean => {
    const raw = node.properties?.className;
    if (Array.isArray(raw)) return raw.includes(className);
    return typeof raw === 'string' && raw.split(/\s+/).includes(className);
};

const shouldSkipElement = (node: Element): boolean => SKIP_TAGS.has(node.tagName) || hasClassName(node, 'animate-fade-in');

const transformElement = (node: Element) => {
    if (!node.children || shouldSkipElement(node)) return;
```

```typescript
// 修复代码
if (child.type === 'element' && !shouldSkipElement(child)) {
    walkElements(child);
}
```

```css
/* 修复代码 */
.streaming-response .animate-fade-in,
.streaming-response .katex-html span {
    opacity: 1;
    animation: almaWordFadeIn 1s ease-in-out;
}
```

**根因分析**：代码块和数学公式不是普通文本容器。它们往往由独立 renderer、异步高亮器或第三方 DOM 结构控制，简单套用通用 fade 规则会破坏这些子系统的稳定性。渲染动画必须对“受控 DOM 区域”保持边界意识。

---

### 问题 8: 流式切片策略只按字符推进，可能截断单词、Markdown 链接和代码 token

**文件**: `src/hooks/useSmoothStreamContent.ts`  
**文件**: `src/components/ai-elements/async-code-block.tsx`

**问题**：原有平滑器每帧只按字符数推进：

```typescript
// 问题代码
charAccumRef.current -= chars;

const nextCount = alignSliceEnd(targetRef.current, Math.min(cur + chars, total));
```

这种做法有三个问题：

1. **词边界被截断**：英文或混合文本可能出现半个单词先显示、另一半后补；
2. **Markdown 链接被截断**：`[text](url)` 若在中途切片，渲染树可能反复从普通文本/链接结构切换；
3. **代码 token 被截断**：代码块中如果高亮内容与原文不同步，流式显示会出现局部重排。

**修复**：在 hook 中引入词边界、标点边界与 Markdown 链接完整性对齐逻辑：

```typescript
// 修复代码
const WORD_CHUNK_LOOKAHEAD_CHARS = 18;

const alignWordChunkEnd = (text: string, start: number, end: number, total: number): number => {
    const alignedEnd = alignSliceEnd(text, end);
    if (alignedEnd <= start || alignedEnd >= total) return alignedEnd;

    const maxLookahead = Math.min(total, alignedEnd + WORD_CHUNK_LOOKAHEAD_CHARS);
    for (let i = alignedEnd; i < maxLookahead; i++) {
        const code = text.charCodeAt(i);
        ...
        if (isSoftWordBoundaryCode(code)) {
            return alignSliceEnd(text, i + 1);
        }
    }

    return alignedEnd;
};
```

```typescript
// 修复代码
const alignStreamingMarkdownLinkEnd = (text: string, start: number, end: number, total: number): number => {
    const scanStart = Math.max(start, end - 600);

    for (let i = scanStart; i < Math.min(end, total); i++) {
        if (text[i] !== '[' || isEscaped(text, i)) continue;
        ...
        if (linkEnd > end) {
            return linkEnd <= total ? linkEnd : Math.max(start, linkStart);
        }
    }

    return end;
};
```

并在推进时使用新的对齐结果：

```typescript
// 修复代码
const nextCount = alignWordChunkEnd(targetRef.current, cur, Math.min(cur + chars, total), total);
charAccumRef.current = Math.max(0, charAccumRef.current - (nextCount - cur));
```

```typescript
// 修复代码
const wordEnd = alignWordChunkEnd(targetRef.current, cur, Math.min(cur + chars, total), total);
const nextCount = alignStreamingMarkdownLinkEnd(targetRef.current, cur, wordEnd, total);
if (nextCount <= cur) {
    phaseRef.current = 'waiting';
    currentCpsRef.current = 0;
    rafRef.current = requestAnimationFrame(tick);
    return;
}
charAccumRef.current = Math.max(0, charAccumRef.current - (nextCount - cur));
```

同时，代码块组件对 raw text 和 highlighted HTML 的流式呈现也进行了 token 级拆分，避免整行/整块重放：

```typescript
// 修复代码
function renderStreamingCodeLine(rawLine: string, keyPrefix: string | number) {
    if (rawLine.length === 0) {
        return (
            <span className="animate-fade-in" data-streaming-code-token={`${keyPrefix}:empty`}>
                {'\u00A0'}
            </span>
        );
    }

    return splitCodeSegments(rawLine).map((segment, segmentIndex) => {
        const key = `${keyPrefix}:${segmentIndex}`;
        if (/^\s+$/.test(segment)) {
            return <span key={key}>{segment}</span>;
        }
        return (
            <span key={key} className="animate-fade-in" data-streaming-code-token={key}>
                {segment}
            </span>
        );
    });
}
```

```typescript
// 修复代码
{hasHighlight && isStreaming ? (
    <>
        {renderStreamingHighlightedLine(highlightedLines[lineIndex] || '', lineIndex)}
        {unhighlightedTail ? renderStreamingCodeLine(unhighlightedTail, `${lineIndex}:tail`) : null}
    </>
) : hasHighlight ? (
    <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
) : isStreaming ? (
    renderStreamingCodeLine(rawLine, lineIndex)
) : (
    <span>{rawLine.length > 0 ? rawLine : '\u00A0'}</span>
)}
```

**根因分析**：流式输出不是单纯的“字符串逐字显示”，而是“结构化文本渐进可视化”。如果切片逻辑不理解 Markdown/代码/词边界，就会把渲染器推入反复修正结构的状态，引发视觉抖动和动画重复。

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `46653072` | fix completed message streamdown rendering |
| `22c862ed` | fix streaming fade replay and smoothness |
| `9378957c` | fix streaming completion remount fade |
| `4e20e87b` | fix(chat): smooth assistant streaming fade |
| `fe2434dd` | fix(chat): stabilize streaming fade-in |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **完成消息重复淡入** | 高 | 已生成完成的助手消息在重挂载、回到线程或重新渲染后再次播放段落/文本 fade 动画 |
| **流式阅读不平滑** | 高 | 文本输出节奏不自然，尾部收束突兀，可能出现跳字或回放感 |
| **代码块显示异常** | 中 | 代码高亮与渐显交错时可能出现局部重复动画、代码 token 重绘或尾部补显示 |
| **滚动跟随体验下降** | 中 | 流式尾部仍在变化时列表已停止跟随，用户在底部阅读时需要手动重新滚动 |
| **界面噪声增加** | 中 | streaming 期间 hover toolbar、usage/memory portal 等辅助 UI 影响专注阅读 |
| **线程打开高度恢复不稳定** | 中 | 历史完成消息如果走平滑路径，可能导致初始高度估算偏差，引发列表跳动 |

## 经验教训

### 1. 动画状态与渲染结构状态必须分离

“是否显示动画”与“是否保留 streaming 渲染树”是两个不同层面的状态。前者属于视觉层，后者属于组件生命周期与 DOM 稳定性策略。如果混用同一个布尔值，极容易在动画结束时触发结构替换，造成重放和闪烁。

**行动项**: 为消息渲染建立明确状态机，至少区分 `history-static`、`live-streaming`、`session-completed-still-stream-tree` 三种状态。

### 2. 流式文本不能只按字符处理，必须理解结构边界

用户看到的是 Markdown、链接、代码和数学公式，而不是纯字符串。逐字符平滑若不考虑词边界、链接闭合和代码 token，会把渲染器逼入“半结构”状态，最终表现为动画抖动和内容回放。

**行动项**: 为流式切片建立统一的“结构安全边界”规则，并添加针对 Markdown 链接、列表、代码块、CJK/英文混排的测试用例。

### 3. 动画逻辑应尽量靠近渲染管线，而不是 React children 层

对于 markdown 流式输出，AST/rehype 级处理比 React 节点级包装更稳定。React children 包装在增量更新场景中更容易触发 reconciliation 抖动，尤其是在虚拟列表和重挂载环境下。

**行动项**: 建立渲染规范，优先在 markdown AST 或 renderer pipeline 中实现流式效果，避免在组件树层面对文本进行二次包裹。

### 4. 虚拟列表、平滑器和动画系统需要共享“视觉完成”定义

流式结束并不代表用户看到的所有变化都已结束。只要 smoother 尾部 flush、代码高亮替换或 CSS fade 仍未完成，列表就仍处在“视觉变化中”。滚动跟随和高度测量不能只依赖 `isLoading`。

**行动项**: 设计统一的 `isVisuallySettling` / `isRenderStable` 信号，供列表滚动、消息渲染和测量逻辑共同消费。

## 预防措施

### 短期
- [ ] 为 `Response`、`ResponseWithCitations`、`AsyncCodeBlock` 增加流式/完成态/重挂载快照测试
- [ ] 增加 E2E 场景：生成中切线程、返回线程、等待完成、滚动到底部观察是否再次淡入
- [ ] 为 `useSmoothStreamContent` 添加单元测试，覆盖词边界、Markdown 链接闭合、CJK 混排、flushOnStop 模式
- [ ] 为虚拟列表添加“流式结束后尾部 settle”埋点，监控停止跟随时机与最终高度变化

### 长期
- [ ] 建立统一的消息渲染状态机，明确区分历史消息、直播消息、完成但未稳定消息
- [ ] 将流式动画、列表测量、滚动跟随整合为统一的“视觉稳定层”协议
- [ ] 为 Markdown/代码/数学渲染建立分区动画机制，禁止跨受控 DOM 区域的通用 CSS 动画策略
- [ ] 在设计评审中引入“虚拟列表 + streaming + remount”联合场景审查，避免局部最优修复反复叠加

## 相关文档

- `src/components/ai-elements/response.tsx` - 普通助手消息的 Streamdown 渲染、流式模式切换与 smoother 接入
- `src/components/ai-elements/response-with-citations.tsx` - 带引用消息的流式渲染、rehype 动画插件接入与调试状态上报
- `src/hooks/useSmoothStreamContent.ts` - 流式内容平滑显示核心逻辑，包含 flush 策略、词边界与 Markdown 链接边界处理
- `src/components/VirtualizedMessageList.tsx` - 虚拟列表滚动跟随和流式结束后的 settle 时长控制
- `src/components/ChatMessageCard.tsx` - 消息卡片 hover toolbar、usage/memory portal 在 streaming 期间的显示控制
- `src/components/ai-elements/fadeText.tsx` - Markdown 文本 fade 动画的 rehype AST 转换实现
- `src/components/ai-elements/async-code-block.tsx` - 代码块流式渲染、高亮 token 拆分与渐显稳定性处理
- `src/index.css` - streaming-response 动画样式、代码/数学区域动画范围控制