# Postmortem: Chat 自动滚动、加载状态和消息版本问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-025 |
| **严重级别** | P1 - 高 (核心聊天体验问题) |
| **影响范围** | 所有用户的聊天滚动、状态管理和消息版本功能 |
| **发生时间** | 2025-12-01 ~ 2025-12-08 |
| **持续时间** | 约 7 天 |
| **修复 Commits** | 12 个 |

## 事故描述

聊天界面的自动滚动、加载状态同步和消息版本管理存在多个互相关联的问题，导致：

1. **自动滚动失效**：首次打开线程或切换线程后，自动滚动到底部的功能不工作
2. **滚动到底部按钮显示异常**：按钮在应该显示时不显示，或位置不正确
3. **加载状态跨线程污染**：一个线程的生成状态影响到另一个线程的显示
4. **消息动画重复播放**：乐观更新的消息被替换时动画重复播放，导致闪烁
5. **流式内容显示在错误版本**：切换消息版本时，流式内容显示在旧版本上
6. **重试时消息显示不正确**：重试时应该隐藏的消息仍然可见
7. **工具执行时间丢失**：切换线程后工具执行计时器重置
8. **流式光标位置错误**：流式光标在多个位置出现而不是消息末尾
9. **输入框焦点丢失**：创建新线程后输入框不自动获取焦点
10. **推理参数丢失**：重试消息时推理强度参数未传递

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 12-01 15:11 | 优化滚动跟随行为 | `ad5f9d8` |
| 12-06 04:00 | 修复滚动到底部按钮显示 | `e8a5775` |
| 12-06 16:26 | 启用 Anthropic 扩展思考并传递推理参数 | `9724010` |
| 12-06 17:51 | 创建新线程后自动聚焦输入框 | `b9e4d06` |
| 12-07 14:01 | 流式光标显示在消息末尾 | `e353408` |
| 12-07 16:14 | 持久化工具执行开始时间，修复线程切换 | `c7ecb99` |
| 12-07 16:46 | 重试时隐藏目标消息及其后所有消息 | `f3ced96` |
| 12-07 21:11 | 防止乐观消息替换时动画重播 | `390be2c` |
| 12-07 23:04 | 线程切换后自动滚动到最新消息 | `32f51bb` |
| 12-08 00:43 | 确保首次打开线程时自动滚动工作 | `5569e4a` |
| 12-08 02:11 | 防止加载状态跨线程共享 | `25e169b` |
| 12-08 02:50 | **主要修复**：防止流式内容显示在错误版本 | `8fcf6de` |

## 根因分析

### 问题 1: ResizeObserver 未在正确时机创建

**文件**: `src/pages/Chat.tsx`

当线程首次加载时，DOM 元素 (`messagesContentRef`) 还不存在，ResizeObserver 未能创建。由于依赖数组使用 `[followBottom]`，线程加载后 effect 不会重新执行。

```typescript
// 问题代码
useEffect(() => {
    const contentEl = messagesContentRef.current;
    if (!contentEl) return;  // 线程加载时这里直接返回

    const resizeObserver = new ResizeObserver(() => {
        if (followBottom) {  // 这里读取的是闭包中的旧值
            scrollToBottom();
        }
    });

    resizeObserver.observe(contentEl);
    return () => resizeObserver.disconnect();
}, [followBottom]);  // 依赖 followBottom 导致频繁重建

// 修复代码
const followBottomRef = useRef(followBottom);
followBottomRef.current = followBottom;  // 同步更新 ref

useEffect(() => {
    const contentEl = messagesContentRef.current;
    if (!contentEl) return;

    const resizeObserver = new ResizeObserver(() => {
        if (followBottomRef.current) {  // 使用 ref 读取最新值
            scrollToBottom();
        }
    });

    resizeObserver.observe(contentEl);
    return () => resizeObserver.disconnect();
}, [currentThread?.id]);  // 依赖线程 ID，确保线程加载后重建
```

### 问题 2: 滚动位置检查时机错误

**文件**: `src/pages/Chat.tsx`

线程切换时，滚动位置检查在消息加载前执行，导致判断不准确。

```typescript
// 问题代码
useEffect(() => {
    const messagesContainer = messagesContainerRef.current;
    if (!messagesContainer) return;
    const isNearBottom = messagesContainer.scrollHeight - messagesContainer.scrollTop
        - messagesContainer.clientHeight <= 80;
    setFollowBottom(isNearBottom);  // 消息还没加载，判断不准确
}, [currentThread?.id]);

// 修复代码 - 使用 refs 追踪线程切换
const prevThreadIdForScrollRef = useRef<string | undefined>(undefined);
const shouldScrollOnMessagesLoadRef = useRef(false);

// 标记需要滚动
useEffect(() => {
    if (currentThread?.id !== prevThreadIdForScrollRef.current) {
        prevThreadIdForScrollRef.current = currentThread?.id;
        shouldScrollOnMessagesLoadRef.current = true;
        setFollowBottom(true);
    }
}, [currentThread?.id]);

// 消息加载后执行滚动
useEffect(() => {
    if (shouldScrollOnMessagesLoadRef.current && currentThread?.messages?.length > 0) {
        shouldScrollOnMessagesLoadRef.current = false;
        requestAnimationFrame(() => {
            messagesEndRef.current?.scrollIntoView({ behavior: 'instant' });
        });
    }
}, [currentThread?.messages]);
```

### 问题 3: Layout 组件 overflow 设置错误

**文件**: `src/components/Layout.tsx`

Layout 的内容包装器使用 `overflow-auto`，导致滚动事件发生在错误的容器上。

```typescript
// 问题代码
<div className="flex-1 overflow-auto min-w-0">  // 滚动发生在这里
    {children}  // Chat 组件的滚动容器无法正确捕获事件
</div>

// 修复代码
<div className="flex-1 overflow-hidden min-w-0">  // 使用 overflow-hidden
    {children}  // 滚动事件正确发生在 Chat 的 messagesContainerRef 上
</div>
```

### 问题 4: 加载状态在线程切换时被错误重置

**文件**: `src/pages/Chat.tsx`

`currentThread` 更新时会重置 `localIsLoading`，但这个更新可能是由于后台 refetch 触发的，而不是用户切换线程。

```typescript
// 问题代码
useEffect(() => {
    if (threadId) {
        const state = getThreadState(threadId);
        setInput(state.input);
        setLocalIsLoading(currentThread?.isGenerating ?? state.isLoading);  // 每次都重置
        setAttachedFiles(state.attachedFiles);
    }
}, [threadId, currentThread?.isGenerating]);  // currentThread 变化就会触发

// 修复代码
const prevThreadIdForStateRef = useRef<string | undefined>(undefined);

useEffect(() => {
    const isThreadSwitch = prevThreadIdForStateRef.current !== threadId;
    prevThreadIdForStateRef.current = threadId;

    if (threadId) {
        const state = getThreadState(threadId);
        const isCurrentThreadSynced = currentThread?.id === threadId;

        // 只在实际切换线程时重置状态
        if (isThreadSwitch) {
            setInput(state.input);
            const serverIsGenerating = isCurrentThreadSynced
                ? currentThread?.isGenerating
                : undefined;
            setLocalIsLoading(serverIsGenerating ?? state.isLoading);
            setAttachedFiles(state.attachedFiles);
        }
    }
}, [threadId, currentThread?.id, currentThread?.isGenerating]);
```

### 问题 5: React Key 不稳定导致动画重播

**文件**: `src/components/ChatMessageCard.tsx`, `src/pages/Chat.tsx`

使用 `message.id` 作为 React key，当乐观消息被服务器返回的真实消息替换时，key 变化导致组件重新挂载，动画重新播放。

```typescript
// 问题代码
{currentThread.messages.map(message => (
    <ChatMessageCard key={message.id} ... />  // ID 变化导致重新挂载
))}

// 修复代码 - 使用 slotId 保持稳定
{currentThread.messages.map(message => (
    <ChatMessageCard key={message.metadata?.slotId || message.id} ... />
))}

// ChatLayout.tsx - 在消息替换时保留 slotId
case 'message_added':
    const messagesWithPreservedSlotIds = thread.messages.map(msg => {
        // 按深度匹配乐观消息，保留其 slotId
        let prevSlotId = prevSlotIdsById.get(msg.id);
        if (!prevSlotId && typeof msg.metadata?.depth === 'number') {
            prevSlotId = prevSlotIdsByDepth.get(msg.metadata.depth);
        }
        if (prevSlotId) {
            return {
                ...msg,
                metadata: { ...msg.metadata, slotId: prevSlotId },
            };
        }
        return msg;
    });
```

### 问题 6: 流式内容显示在错误的消息版本

**文件**: `electron/server.ts`, `src/components/ChatLayout.tsx`

当用户在 AI 生成时切换消息版本，流式内容继续被追加到旧版本的消息上。

```typescript
// 问题代码 - 后端不检查 activePath
for await (const uiMessage of readUIMessageStream({...})) {
    // 直接广播，不管消息是否在当前活跃路径中
    this.broadcastThreadSync('message_streaming', this.enrichMessageForBroadcast(m));
}

// 修复代码 - 后端添加 activePath 检查
let cachedActivePath: string[] = [];
let lastActivePathRefresh = 0;
const ACTIVE_PATH_REFRESH_INTERVAL = 500;

const refreshActivePath = () => {
    const now = Date.now();
    if (now - lastActivePathRefresh > ACTIVE_PATH_REFRESH_INTERVAL) {
        const thread = databaseService.getThreadById(threadId);
        cachedActivePath = (thread?.metadata as any)?.activePath || [];
        lastActivePathRefresh = now;
    }
    return cachedActivePath;
};

// 在广播前检查
const currentActivePath = refreshActivePath();
const isInActivePath = currentActivePath.length === 0
    || currentActivePath.includes(m.id);

if (isInActivePath) {
    this.broadcastThreadSync('message_streaming', this.enrichMessageForBroadcast(m));
}
```

```typescript
// 前端添加 activePathRef 过滤
const activePathRef = useRef<string[]>([]);

// 在 message_streaming 处理中检查
if (message.type === 'message_streaming') {
    const messageData = message.data as ChatMessage;
    // 只更新当前活跃路径中的消息
    if (activePathRef.current.length > 0
        && !activePathRef.current.includes(messageData.id)) {
        return;
    }
    // ... 正常处理
}
```

### 问题 7: 工具执行时间在组件重挂载后丢失

**文件**: `electron/server.ts`, `src/components/ChatMessageCard.tsx`

工具执行计时使用 `performance.now()` 存储在组件本地状态，线程切换后组件重挂载，计时器重置。

```typescript
// 问题代码 - 只使用本地 performance.now()
const startTimeRef = useRef<number | null>(null);

useEffect(() => {
    if (part.state === 'input-available') {
        if (startTimeRef.current == null) {
            startTimeRef.current = performance.now();  // 重挂载后丢失
        }
    }
}, [part.state]);

// 修复代码 - 后端持久化开始时间戳
type ToolCallTimingTracker = {
    startTimes: Map<string, number>;
    startTimestamps: Map<string, number>;  // 新增：墙钟时间戳
    durations: Map<string, number>;
};

// 保存时间戳到消息数据
if (!tracker.startTimestamps.has(toolCallId)) {
    tracker.startTimestamps.set(toolCallId, Date.now());
}
(part as Record<string, unknown>).executionStartedAt =
    tracker.startTimestamps.get(toolCallId);

// 前端从持久化数据恢复
const executionStartedAt = getToolExecutionStartedAt(part);
if (executionStartedAt != null) {
    getElapsed = () => Math.max(0, Math.round(Date.now() - executionStartedAt));
}
```

### 问题 8: 重试时未隐藏目标消息之后的所有消息

**文件**: `src/pages/Chat.tsx`

重试时只隐藏被重试的消息，而不是该消息及其后续所有消息。

```typescript
// 问题代码
{currentThread.messages.map(message => {
    if (retryingMessageId && message.id === retryingMessageId) {
        return null;  // 只隐藏目标消息
    }
    // ...
})}

// 修复代码 - 隐藏目标及其后所有消息
const retryingMessageIndex = useMemo(() => {
    if (!retryingMessageId || !currentThread?.messages) return -1;
    return currentThread.messages.findIndex(m => m.id === retryingMessageId);
}, [retryingMessageId, currentThread?.messages]);

{currentThread.messages.map((message, index) => {
    if (retryingMessageIndex !== -1 && index >= retryingMessageIndex) {
        return null;  // 隐藏目标及之后的所有消息
    }
    // ...
})}
```

### 问题 9: 流式光标在多个位置出现

**文件**: `src/components/ChatMessageCard.tsx`

每个文本部分都显示流式光标，当消息包含文本和工具调用交替时出现多个光标。

```typescript
// 问题代码
case 'text':
    return (
        <Response isStreaming={isStreaming}>  // 所有文本部分都显示光标
            {part.text}
        </Response>
    );

// 修复代码 - 只在最后一个组显示光标
return groupedParts.map((group, groupIdx) => {
    const isLastGroup = groupIdx === groupedParts.length - 1;

    if (isToolUIPart(part)) {
        const showCursor = isStreaming && isLastGroup;
        return (
            <div className={showCursor ? 'with-streaming-cursor' : undefined}>
                <ToolCallBlock part={part} />
            </div>
        );
    }

    case 'text': {
        const showCursor = isStreaming && isLastGroup;
        return (
            <Response isStreaming={showCursor}>  // 只在最后一组显示
                {part.text}
            </Response>
        );
    }
});
```

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能异常** | 高 | 自动滚动失效，用户需手动滚动查看新消息 |
| **状态错乱** | 高 | 加载状态显示在错误的线程中 |
| **视觉问题** | 中 | 消息动画重复播放，闪烁 |
| **数据显示错误** | 高 | 流式内容显示在错误的消息版本 |
| **用户体验** | 中 | 输入框焦点丢失，需要点击才能输入 |
| **计时不准** | 低 | 工具执行时间在切换后重置 |

## 经验教训

### 1. React useEffect 依赖需要精确设计

依赖数组的选择直接影响 effect 的执行时机。使用不稳定的依赖（如对象引用）会导致过度执行，而遗漏依赖则可能导致执行不足。

**最佳实践**:
- 使用 ref 保存回调需要读取但不应触发重建的值
- 依赖列表中使用原始值而非对象引用
- 需要在特定时机执行时，使用 ref 标记而非 state

### 2. 乐观更新需要稳定的标识符

当使用乐观更新时，确保 React key 在整个生命周期内保持稳定，避免因 key 变化导致的组件重挂载。

**最佳实践**:
- 使用 `slotId` 而非 `id` 作为列表项的 key
- 在后端消息返回时保留前端的临时标识符

### 3. 多线程状态管理需要严格隔离

当应用支持多线程/多会话时，确保状态更新不会意外影响其他线程。

**最佳实践**:
- 在状态更新前检查当前活跃的上下文
- 使用 ref 追踪"真正的"上下文切换
- 后端广播事件时检查目标是否在当前活跃路径中

### 4. 时序敏感的数据需要持久化

依赖本地状态（如 `performance.now()`）的计时器在组件生命周期中断后会丢失。

**最佳实践**:
- 使用服务器时间戳（墙钟时间）持久化时序数据
- 在组件恢复时从持久化数据重建状态

### 5. CSS overflow 属性影响事件传播

父容器的 `overflow` 设置会影响子组件的滚动事件捕获。

**最佳实践**:
- 使用 `overflow-hidden` 作为布局容器的默认值
- 只在实际需要滚动的容器上使用 `overflow-auto`

## 预防措施

### 短期

- [ ] 添加自动滚动的单元测试
- [ ] 添加线程切换时状态隔离的集成测试
- [ ] 添加乐观更新的 key 稳定性测试
- [ ] 审查所有使用 `overflow-auto` 的组件

### 长期

- [ ] 建立 React useEffect 依赖审查清单
- [ ] 实现统一的多线程状态管理框架
- [ ] 添加 E2E 测试覆盖线程切换和滚动场景
- [ ] 重构消息版本管理为显式的状态机

## 架构建议

### 自动滚动状态机

```
                    ┌─────────────────┐
                    │     IDLE        │
                    └────────┬────────┘
                             │ 用户滚动到底部
                             ▼
                    ┌─────────────────┐
                    │  FOLLOW_BOTTOM  │ ← 自动跟随新内容
                    └────────┬────────┘
                             │ 用户向上滚动
                             ▼
                    ┌─────────────────┐
                    │   DETACHED      │ ← 不自动滚动
                    └────────┬────────┘
                             │ 用户点击"滚动到底部"
                             ▼
                    ┌─────────────────┐
                    │  SCROLL_TO_END  │ ← 一次性滚动
                    └────────┴────────┘
                             │ 滚动完成
                             ▼
                    ┌─────────────────┐
                    │  FOLLOW_BOTTOM  │
                    └─────────────────┘
```

### 消息版本路径追踪

```
                    Thread
                       │
                       ├── Message A (depth: 0)
                       │
                       ├── Message B (depth: 1)
                       │       │
                       │       ├── Version B1 (activePath: [A, B1])
                       │       │       │
                       │       │       └── Message C1 (streaming)
                       │       │
                       │       └── Version B2 (activePath: [A, B2]) ← 当前显示
                       │               │
                       │               └── Message C2
                       │
                       └── activePathRef 追踪当前显示的路径
```

## 相关文档

- `src/pages/Chat.tsx` - 聊天页面主逻辑
- `src/components/ChatLayout.tsx` - 消息状态管理和 WebSocket 处理
- `src/components/ChatMessageCard.tsx` - 消息卡片组件
- `src/components/Layout.tsx` - 布局组件
- `electron/server.ts` - 后端 API 和流式处理
