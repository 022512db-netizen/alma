# Postmortem: 新建聊天握手动画协调异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-119 |
| **严重级别** | P2 - 中等严重（核心交互异常，影响首屏体验与视觉一致性） |
| **影响范围** | 所有通过“新建聊天”入口提交首条消息，并触发新聊天预览 → Chat 页面切换握手动画的用户；受影响功能包括用户消息预览、Chat 首屏渲染、消息入场动画、sheen 高光动画、浮动 Artifact Bar 出现时的位移动画，以及侧边栏新线程展示 |
| **发生时间** | 2026-05-05 02:14 ~ 2026-05-05 03:19 |
| **持续时间** | 约 1 小时 5 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

在“新建聊天”提交首条消息的交互链路中，系统尝试将多个动画阶段拼接成一次连续的“握手”体验：输入框下滑、用户消息预览上移、路由切换到 Chat、Chat 页面承接已提交的用户消息、消息区右侧 padding 变化推动消息左移、浮动 Artifact Bar 淡入，以及用户消息表面的 sheen 高光扫过。  
然而，这一链路涉及 `Main.tsx`、`ChatLayout.tsx`、`ChatMessageCard.tsx`、`ArtifactSidebar.tsx`、`ProjectSidebar.tsx` 与全局 CSS 的协同，多个模块同时依赖缓存预热、SWR 重验证、组件 remount 行为、消息“新鲜度”判定和动画时间轴。当这些机制未严格对齐时，出现了以下问题：

1. **用户消息在切换过程中消失或闪断**：`Main.tsx` 预热写入的 optimistic message 被 `ChatLayout.tsx` 的 SWR 默认 stale revalidate 覆盖，导致 Chat 首屏短暂失去该消息。
2. **消息入场动画重复播放**：optimistic → real message 交换过程中，组件 remount 触发 `ChatMessageCard.tsx` 再次执行 floatIn + sheen，产生二次入场感。
3. **sheen 高光缺失、被截断或看不到**：预览端去掉 sheen 后，Chat 端的接续 sheen 又因判断顺序/时间窗问题未能可靠触发；后续即便恢复预览 sheen，因 0.45s 延迟过长，预览组件常在高光出现前已卸载。
4. **左移动画不可见或与浮动栏重叠**：右侧 `pr-3 → pr-16` 的 padding 过渡在消息 DOM 尚未稳定存在时触发，视觉上看不到“消息被推向左侧”；浮动 Artifact Bar 的出现时机若过早，会与消息占位重叠。
5. **侧边栏线程项短暂重复**：新线程创建后，SWR optimistic prepend 与 WebSocket `thread_updated` 事件可能同时插入相同线程，造成新聊天列表瞬时重复。

该问题不涉及数据错误或安全泄漏，但直接影响新建聊天的首屏核心体验，表现为闪烁、动画中断、重复动画、位置错乱与 UI 不一致，因此定级为 **P2**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-05 02:14 | 首次实现新建聊天握手动画协同：预热线程缓存、用户消息预渲染、浮动 Artifact Bar 动画、Chat 侧 sheen 接续 | `c1ef3b1c` |
| 2026-05-05 02:41 | 修复 sheen 未稳定触发：恢复预览 sheen，并调整 slot-set 检查顺序 | `8ba26ee9` |
| 2026-05-05 02:49 | 修复预览 sheen 实际不可见：移除 0.45s 延迟，让动画在预览存活窗口内播放 | `a14eae4a` |
| 2026-05-05 03:19 | 综合协调修复：补充问题说明、稳定线程切换注释与依赖语义，收敛动画接力策略 | `278a1557` |

## 根因分析

### 核心问题：跨页面握手动画依赖多个异步与渲染时序，但缺少单一、稳定的“动画状态来源”

本次事故本质上不是单点 bug，而是一个**跨页面、跨缓存层、跨动画层的时序协调失败**：

- `Main.tsx` 负责新聊天预览动画与 optimistic 写入；
- `ChatLayout.tsx` 负责基于 SWR 读取线程；
- `ChatMessageCard.tsx` 负责判断消息是否播放入场动画；
- `ArtifactSidebar.tsx` 负责浮动栏进入；
- `index.css` 负责 sheen 的具体表现。

问题在于：**这些模块分别依据不同信号做决策**，如：
- “消息是否新鲜”使用 `createdAt/timestamp`;
- “是否跳过完整入场”使用 threadId 或 slotId；
- “消息是否应存在”依赖 SWR cache 与后台 revalidate；
- “浮动栏何时出现”依赖 workspace 状态与延迟；
- “高光何时可见”依赖 CSS delay 与组件生命周期。

在没有统一状态机的前提下，任何一个环节的默认行为（如 SWR stale revalidate、组件 remount、时间阈值判断）都可能打断整条握手链路。

---

### 问题 1: SWR 默认 stale revalidate 覆盖 optimistic 用户消息，导致 Chat 首屏闪断

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
`Main.tsx` 在跳转到 Chat 前，会预热 `thread-${threadId}` 的 SWR cache 并注入 optimistic 用户消息，目的是让 Chat 页面首次渲染时就能直接显示该消息，避免“Loading...”或消息缺失。但 `useSWR` 默认会对 stale 数据进行后台重验证，返回数据库中的“空线程快照”后覆盖 optimistic 消息，导致用户在动画切换中看到消息消失、重新出现，或左移动画根本无可见载体。

```typescript
// 问题代码
const { data: swrThread } = useSWR(threadId ? `thread-${threadId}` : null, () => fetchThread(threadId!), {
    revalidateOnFocus: false,
    revalidateOnReconnect: false,
    dedupingInterval: 2000, // Dedupe requests within 2 seconds
    keepPreviousData: true,
});
```

**修复**：  
修复包含两层：

1. 从 SWR cache 初始化 `currentThread`，保证首次 render 就能拿到预热线程数据。
2. 显式设置 `revalidateIfStale: false`，禁止在新聊天握手窗口内用后台 refetch 覆盖 optimistic message。

```typescript
// 修复代码
const { cache } = useSWRConfig();
// Initialize currentThread from the SWR cache when available so the very
// first render after navigation (e.g. from new-chat in src/pages/Main.tsx,
// which pre-warms the cache before navigate) already has thread data and
// Chat.tsx skips its "Loading..." screen — eliminating the post-animation
// flash.
const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(() => {
    if (!threadId) return null;
    const entry = cache.get(`thread-${threadId}`);
    const cached = (entry as { data?: ChatThreadWithMessages } | undefined)?.data;
    return cached && cached.id === threadId ? cached : null;
});

const { data: swrThread } = useSWR(threadId ? `thread-${threadId}` : null, () => fetchThread(threadId!), {
    revalidateOnFocus: false,
    revalidateOnReconnect: false,
    revalidateIfStale: false,
    dedupingInterval: 2000, // Dedupe requests within 2 seconds
    keepPreviousData: true,
});
```

**根因深入分析**：  
这不是普通“加载闪烁”，而是**optimistic UI 与 SWR 默认一致性策略的冲突**。在多数场景下，stale revalidate 是正确行为；但在“先写 optimistic、再路由切换、最后自动提交”的瞬时链路中，后台 refetch 得到的反而是更“旧”的真实数据。系统把“后到达的响应”误当成“更权威的新状态”，从而破坏了动画承接。

---

### 问题 2: 用户消息入场动画的跳过逻辑依赖不稳定判定，导致 remount 后重复动画

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：  
最初 `animateUserEntry` 是布尔值，且依赖消息创建时间判断是否属于“新消息”。这在 optimistic → real message 交换、卡片 remount、key 变化时并不稳定：同一个逻辑消息可能被当成一条“新消息”再次执行完整 floatIn + sheen，造成用户看到消息重复飞入。

```typescript
// 问题代码
animateUserEntry?: boolean;
```

```typescript
// 问题代码
animateUserEntry = false,
```

```typescript
// 问题代码
className={animateUserEntry ? 'message-user-entry' : undefined}
```

```typescript
// 问题代码
const animateUserEntry = useMemo(() => {
    if (!isUser) return false;
    const timestampSource = message.createdAt || message.timestamp;
    if (!timestampSource) return false;
    const createdAtMs = new Date(timestampSource).getTime();
    if (Number.isNaN(createdAtMs)) return false;
    const diff = Date.now() - createdAtMs;
    return diff <= 4000 || diff < 0;
}, [isUser, message.createdAt, message.timestamp]);
```

```typescript
// 问题代码
animateUserEntry={!isDeleting && animateUserEntry}
```

**修复**：  
将布尔开关改为三态：`'full' | 'sheen-only' | 'none'`。  
通过 `slotId` + `window.__skipUserMessageEntryForSlots` 标记“这是握手过程中已经在 Main 侧预演过的那条逻辑消息”，使其在 Chat 侧只接续 sheen、不再重播 floatIn。并使用 `useState` lazy init 锁定单个卡片实例的动画模式，避免后续 re-render 反复变化。

```typescript
// 修复代码
animateUserEntry?: 'full' | 'sheen-only' | 'none';
```

```typescript
// 修复代码
animateUserEntry = 'none',
```

```typescript
// 修复代码
className={
    animateUserEntry === 'full' ? 'message-user-entry' : animateUserEntry === 'sheen-only' ? 'message-user-sheen-continue' : undefined
}
```

```typescript
// 修复代码
const [animateUserEntry] = useState<'full' | 'sheen-only' | 'none'>(() => {
    if (!isUser) return 'none';
    const timestampSource = message.createdAt || message.timestamp;
    if (!timestampSource) return 'none';
    const createdAtMs = new Date(timestampSource).getTime();
    if (Number.isNaN(createdAtMs)) return 'none';
    const diff = Date.now() - createdAtMs;
    if (diff > 4000 && diff >= 0) return 'none';
    // Slot-keyed (preserved across optimistic→real swap by ChatLayout's
    // message_added handler) so even a transient remount during the swap
    // continues to read the same value rather than starting fresh.
    const slotId = message.metadata?.slotId;
    if (typeof window !== 'undefined' && slotId && window.__skipUserMessageEntryForSlots?.has(slotId)) {
        return 'sheen-only';
    }
    return 'full';
});
```

```typescript
// 修复代码
animateUserEntry={isDeleting ? 'none' : animateUserEntry}
```

**根因深入分析**：  
这里的关键错误是把“是否播放动画”绑定到**物理消息实例**（createdAt、组件 mount）而不是**逻辑消息身份**（slotId）。在 optimistic → real swap 中，物理实例会变，但用户感知上它们是同一条消息。没有逻辑层主键，动画系统就会把一次握手拆成两次入场。

---

### 问题 3: slot-set 检查顺序错误，导致握手消息在时间阈值失败后直接失去 sheen

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：  
在一次修复尝试中，Chat 侧 sheen 的继续播放依赖 `slotId` 是否存在于 `__skipUserMessageEntryForSlots`。但该检查放在“消息是否足够新鲜”的时间门槛之后。如果 optimistic → real swap 稍慢，或服务端 `createdAt` 与本地时钟有偏差，`diff > 4000` 会先返回 `'none'`，根本到不了 slot-set 判断，导致握手消息既不完整入场，也没有接续 sheen。

```typescript
// 问题代码
const [animateUserEntry] = useState<'full' | 'sheen-only' | 'none'>(() => {
    if (!isUser) return 'none';
    const timestampSource = message.createdAt || message.timestamp;
    if (!timestampSource) return 'none';
    const createdAtMs = new Date(timestampSource).getTime();
    if (Number.isNaN(createdAtMs)) return 'none';
    const diff = Date.now() - createdAtMs;
    if (diff > 4000 && diff >= 0) return 'none';
    // Slot-keyed (preserved across optimistic→real swap by ChatLayout's
    // message_added handler) so even a transient remount during the swap
    // continues to read the same value rather than starting fresh.
    const slotId = message.metadata?.slotId;
    if (typeof window !== 'undefined' && slotId && window.__skipUserMessageEntryForSlots?.has(slotId)) {
        return 'sheen-only';
    }
    return 'full';
});
```

**修复**：  
先执行 slot-set 检查，再执行 freshness gate。这样只要是同一条握手消息，无论 createdAt 轻微漂移还是切换耗时稍长，仍然能稳定进入 `'sheen-only'` 模式。

```typescript
// 修复代码
const [animateUserEntry] = useState<'full' | 'sheen-only' | 'none'>(() => {
    if (!isUser) return 'none';
    // Slot-keyed handshake check FIRST so it bypasses the freshness gate
    // below. Otherwise: if the optimistic→real swap delivers a real
    // message whose `createdAt` came from the server with a clock skew
    // (or the swap takes >4s), the diff check would return 'none' before
    // we ever reach the slot-set lookup, and sheen wouldn't play.
    // slotId is preserved across the swap by ChatLayout's message_added
    // handler, so every mount/remount in the same logical message reads
    // the same value.
    const slotId = message.metadata?.slotId;
    if (typeof window !== 'undefined' && slotId && window.__skipUserMessageEntryForSlots?.has(slotId)) {
        return 'sheen-only';
    }
    const timestampSource = message.createdAt || message.timestamp;
    if (!timestampSource) return 'none';
    const createdAtMs = new Date(timestampSource).getTime();
    if (Number.isNaN(createdAtMs)) return 'none';
    const diff = Date.now() - createdAtMs;
    if (diff > 4000 && diff >= 0) return 'none';
    return 'full';
});
```

**根因深入分析**：  
这是典型的**优先级错误**。握手消息的识别条件（slotId）是强语义信号，而 freshness gate 只是弱启发式信号。系统先用弱信号做拦截，导致强信号失效。凡是涉及 optimistic swap、服务端回填时间戳、跨组件重挂载的链路，都不应优先依赖墙钟时间判断。

---

### 问题 4: 预览 sheen 被移除后，Chat 侧接续又不稳定，导致用户完全看不到高光效果

**文件**: `src/pages/Main.tsx`

**问题**：  
在首个实现中，为了避免“预览与 Chat 两边都播 sheen”造成重复，预览消息上的 `message-user-sheen-only` 被移除，假设 Chat 侧的 `message-user-sheen-continue` 能无缝接管。但由于问题 3 中的判断顺序缺陷，Chat 侧 sheen 并不可靠，最终用户在新建聊天提交流程中经常**完全看不到 sheen**。

```typescript
// 问题代码
className="overflow-hidden rounded-[24px_4px_24px_24px] bg-[var(--chat-user-bg)] px-4 py-3 text-ui-base whitespace-pre-wrap text-[var(--chat-user-foreground)] shadow-sm"
```

**修复**：  
恢复预览阶段的 `message-user-sheen-only`，确保用户至少在预览 bubble 存活期间能看到一轮高光动画；Chat 侧则继续尝试做接续。

```typescript
// 修复代码
className="message-user-sheen-only overflow-hidden rounded-[24px_4px_24px_24px] bg-[var(--chat-user-bg)] px-4 py-3 text-ui-base whitespace-pre-wrap text-[var(--chat-user-foreground)] shadow-sm"
```

**根因深入分析**：  
这是一次典型的“理想接续替代了可靠兜底”。预览 sheen 被删掉，相当于把所有成功条件都押在 Chat 侧接续逻辑上；而 Chat 侧又依赖缓存、时钟、新鲜度、slot-set 与 remount 等多个因素。结果是动画链路失去冗余，任何单点失效都表现为“没有 sheen”。

---

### 问题 5: 预览 sheen 的 0.45s 延迟过长，导致动画通常来不及显示

**文件**: `src/index.css`

**问题**：  
即使恢复了预览的 `message-user-sheen-only`，其 CSS 动画仍带有 `0.45s` 延迟。而该 sheen 动画总时长为 `0.9s`，且主要可见度峰值大约在 30% 处，即开始后约 `270ms`。叠加后意味着用户往往要在预览挂载后约 `720ms` 才能明显看到 sheen，但实际预览一般在 `500~900ms` 内就会因导航而卸载，导致高光大概率来不及出现。

```css
/* 问题代码 */
.message-user-sheen-only::after {
    content: '';
    position: absolute;
    inset: 0;
    pointer-events: none;
    background: linear-gradient(120deg, rgba(255, 255, 255, 0.35), rgba(255, 255, 255, 0));
    opacity: 0;
    transform: translateX(-120%) skewX(-12deg);
    animation: userMessageSheen 0.9s ease-out 0.45s forwards;
}
```

**修复**：  
移除延迟，让 sheen 在预览挂载时立即开始播放，确保在短生命周期内可见。

```css
/* 修复代码 */
.message-user-sheen-only::after {
    content: '';
    position: absolute;
    inset: 0;
    pointer-events: none;
    background: linear-gradient(120deg, rgba(255, 255, 255, 0.35), rgba(255, 255, 255, 0));
    opacity: 0;
    transform: translateX(-120%) skewX(-12deg);
    animation: userMessageSheen 0.9s ease-out 0s forwards;
}
```

**根因深入分析**：  
这是**动画设计时间轴没有和组件真实生命周期对齐**。在静态页面上，延迟 450ms 可以让 sheen 在 slide-up 之后显得更优雅；但在“挂载即导航”的过渡场景中，这个延迟几乎消耗了预览的全部存活时间。动画参数不能脱离页面切换时长单独设计。

---

### 问题 6: 浮动 Artifact Bar 的出现与消息左移不同步，导致位移动画不可见或视觉重叠

**文件**: `src/components/artifacts/ArtifactSidebar.tsx`

**问题**：  
浮动 Artifact Bar 原先仅使用常规 `div` 加 CSS transition 控制开关，没有独立的挂载入场动画，也未严格与消息容器 `pr-3 → pr-16` 的 padding 过渡进行节奏对齐。如果栏位过早出现，消息还没来得及从 `pr-3` 位置稳定渲染，用户会看到“栏突然弹出”或“消息尚未左移就与栏位占位发生冲突”。

```typescript
// 问题代码
<div
    className={cn(
        'fixed right-3 top-14 z-40',
        'flex flex-col items-center px-1 py-1.5 gap-0.5',
        'bg-background/95 backdrop-blur-sm',
        'border border-border/60 rounded-xl shadow-lg',
        'transition-all ease-out',
        isOpen ? 'opacity-0 scale-90 pointer-events-none' : 'opacity-100 scale-100'
    )}
    style={{ transitionDuration: `${ANIMATION_DURATION}ms` }}
>
```

**修复**：  
改用 `motion.div` 明确建模挂载初始态、目标态和延迟，使浮动栏从右侧滑入并与消息区 padding 过渡保持统一节奏；通过 `delay: 0.18` 避免 bar 在消息尚未左移出安全区时就显现。

```typescript
// 修复代码
<motion.div
    initial={{ opacity: 0, scale: 0.92, x: 24 }}
    animate={{
        opacity: isOpen ? 0 : 1,
        scale: isOpen ? 0.9 : 1,
        x: 0,
    }}
    transition={{
        duration: 0.35,
        ease: [0.32, 0.72, 0, 1],
        delay: 0.18,
    }}
    className={cn(
        'fixed right-3 top-14 z-40',
        'flex flex-col items-center px-1 py-1.5 gap-0.5',
        'bg-background/95 backdrop-blur-sm',
        'border border-border/60 rounded-xl shadow-lg'
    )}
    style={{ pointerEvents: isOpen ? 'none' : 'auto' }}
>
```

**根因深入分析**：  
问题不在于 bar 本身，而在于**两个视觉事件由两个独立系统驱动**：消息位移由布局 padding 过渡驱动，bar 出现由显示状态驱动。它们没有共享一个受控时间轴，因此会出现“还没让路就先入场”或“位移动画发生时消息 DOM 根本还不存在”的现象。

---

### 问题 7: 侧边栏新线程 optimistic prepend 与 WebSocket 事件竞争，导致线程短暂重复

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：  
新建线程时，前端会先通过 SWR mutate optimistic 地把线程插到列表顶部；与此同时，`updateThread()` 触发的 WebSocket `thread_updated` 事件也可能将同一线程写入缓存。若 optimistic 逻辑无去重，列表会短暂出现两个相同线程项，直到稍后的 refetch 才恢复。

```typescript
// 问题代码
await mutate(
    (currentThreads: ChatThread[] | undefined) => {
        if (!currentThreads) return [thread];
        return [thread, ...currentThreads];
    },
    { revalidate: false }
);
```

**修复**：  
在 prepend 前按 `id` 去重；若缓存中已存在同一线程，则先过滤旧项，再将新项放到顶部。

```typescript
// 修复代码
await mutate(
    (currentThreads: ChatThread[] | undefined) => {
        if (!currentThreads) return [thread];
        if (currentThreads.some(t => t.id === thread.id)) {
            return [thread, ...currentThreads.filter(t => t.id !== thread.id)];
        }
        return [thread, ...currentThreads];
    },
    { revalidate: false }
);
```

**根因深入分析**：  
这是 optimistic 更新与实时事件并行时常见的一致性问题。前端假设“自己是唯一写入者”，但实际上 WebSocket listener 也是写入者。若不把缓存更新设计成幂等操作，列表类 UI 很容易出现瞬时重复。

---

### 问题 8: 线程切换状态重置逻辑依赖说明不清，容易引发后续维护误改

**文件**: `src/pages/Chat.tsx`

**问题**：  
虽然该处不是本次可见异常的直接根因，但修复提交中补充了关键语义说明：`isNewChatArrival` 通过 `useState` lazy init 在组件首次渲染时捕获，并应在整个组件生命周期内保持稳定，不应加入 effect 依赖中。若维护者误把它加入依赖，线程切换时的状态重置将被非预期触发，未来可能重新引入动画抖动或多次 reset。

```typescript
// 问题代码
// isNewChatArrival is intentionally captured at component mount via
// useState lazy init and stable for the lifetime of this Chat — it
// doesn't need to be a dep here.
```

**修复**：  
通过更精确的注释明确“只在真实 threadId 变化时触发 reset effect”的设计意图，降低后续维护误改风险。

```typescript
// 修复代码
// isNewChatArrival is captured via useState lazy init at first render
// and is stable for the lifetime of this component — intentionally not
// a dep, so this reset effect runs only on actual threadId changes.
```

**根因深入分析**：  
复杂动画系统往往不只是代码问题，还包括**设计意图是否被准确表达**。当状态捕获语义不清晰时，未来稍微“顺手修 lint”就可能破坏整个时序假设。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c1ef3b1c` | feat(chat): coordinate composer slide + user-message sheen on new-chat handshake |
| `8ba26ee9` | fix(chat): restore preview sheen + slot-set check ordering |
| `a14eae4a` | fix(chat): drop the 0.45s delay on preview sheen so it actually plays |
| `278a1557` | fix(chat): coordinate user-message animations on new-chat handshake |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **首屏消息闪断** | 高 | 新建聊天提交后，用户消息在 Chat 首屏可能短暂消失或重新出现 |
| **动画重复播放** | 中 | 同一条用户消息可能在预览后又在 Chat 内再次完整飞入，造成“重影式”入场 |
| **高光动画缺失** | 中 | 用户期望的 sheen 扫光效果未出现、被截断，或只偶发出现 |
| **位移动画不连续** | 中 | 消息向左让位给 Artifact Bar 的过程不可见，视觉上像突然跳位 |
| **浮动栏入场突兀** | 低 | Artifact Bar 可能过早出现或缺乏与消息位移的一致节奏 |
| **侧边栏线程重复** | 低 | 新建线程在列表顶部可能短暂出现两条相同记录 |
| **整体体验不一致** | 中 | 新建聊天从输入到进入正式对话的过渡不稳定，降低产品完成度与可信感 |

## 经验教训

### 1. 跨页面动画必须基于“逻辑实体标识”，不能依赖时间戳或组件挂载时机

本次问题中，同一条用户消息在预览态、optimistic 态、真实消息态之间发生了物理实例切换。若动画系统仍依赖 `createdAt`、组件 mount、路由切换瞬间的状态，就会把一次动作识别成多次。`slotId` 这样的逻辑主键才是握手动画跨阶段连续性的正确依据。

**行动项**: 为所有 optimistic → real swap 的 UI 过渡建立统一的逻辑实体标识规范，禁止仅靠时间窗判断是否播放关键动画。

### 2. optimistic UI 与缓存重验证必须针对“过渡窗口”做策略隔离

SWR 默认 stale revalidate 在大多数页面是正确的，但在“先写 optimistic、再跳转、最后自动提交”的握手路径上，会让看似更新的后台数据覆盖更符合用户预期的本地状态。默认一致性策略不能直接套用到动画敏感链路。

**行动项**: 为涉及路由切换与 optimistic 预热的 SWR key 建立专门约定，明确何时禁用 `revalidateIfStale`、何时依赖事件流保持新鲜度。

### 3. 动画时间轴必须与组件真实生命周期对齐

`message-user-sheen-only` 的 0.45s delay 在静态视图里合理，但在预览仅存活 500~900ms 的场景里几乎注定失败。动画设计若不以真实生命周期和导航耗时为边界，就会出现“理论优雅、实际不可见”的情况。

**行动项**: 为所有过渡动画建立“可见性预算”检查，评估延迟、时长与组件典型生命周期是否匹配。

### 4. 实时事件与 optimistic 更新必须幂等化

`ProjectSidebar.tsx` 的重复线程并非单一逻辑错误，而是 optimistic mutate 与 WebSocket listener 同时写入的自然结果。所有列表型缓存更新都应默认按主键去重。

**行动项**: 抽象统一的 SWR 列表更新工具，内置按 `id` 幂等合并能力，避免业务代码重复处理。

## 预防措施

### 短期
- [ ] 为“新建聊天提交首条消息”添加集成测试，覆盖预览 → Chat 切换、optimistic message 可见性、sheen 是否触发、Artifact Bar 入场时序
- [ ] 为 `ChatMessageCard` 增加测试用例，验证 `slotId` 存在时在 remount/real swap 后仍只播放 `sheen-only`
- [ ] 为 `ProjectSidebar` 的线程列表 mutate 添加重复项检测日志，便于发现 optimistic 与 WebSocket 竞争写入
- [ ] 为新聊天握手链路增加调试埋点：记录预览挂载时间、导航时间、Chat 首屏时间、消息渲染时间、sheen 开始时间

### 长期
- [ ] 将新建聊天握手重构为显式状态机（previewing / navigating / hydrated / settled），统一驱动 Main、Chat、Artifact Bar 与消息动画
- [ ] 为动画敏感的 SWR 数据层引入“过渡期缓存策略”，避免默认重验证破坏首屏连续性
- [ ] 建立跨页面动画设计规范，要求所有过渡效果提供逻辑实体主键、可见性预算、挂载/卸载时序说明
- [ ] 引入端到端视觉回归测试，自动检测消息闪断、重复入场、高光缺失和侧边栏重复项等问题

## 相关文档

- `src/components/ChatLayout.tsx` - Chat 线程数据加载、SWR 缓存初始化与新聊天首屏承接
- `src/components/ChatMessageCard.tsx` - 用户消息入场动画与 sheen 接续逻辑
- `src/components/ProjectSidebar.tsx` - 新线程列表 optimistic 更新与去重逻辑
- `src/components/artifacts/ArtifactSidebar.tsx` - 浮动 Artifact Bar 的挂载与入场动画
- `src/index.css` - `message-user-sheen-only`、`message-user-sheen-continue` 等动画样式定义
- `src/pages/Chat.tsx` - Chat 页面线程切换重置逻辑与新聊天到达语义说明
- `src/pages/Main.tsx` - 新建聊天预览消息、握手动画起点与缓存预热入口