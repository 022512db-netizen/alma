# Postmortem: Streaming Delta 性能与实时更新问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-019 |
| **严重级别** | P1 - 高 (核心流式功能严重受损) |
| **影响范围** | 所有用户的实时流式响应体验 |
| **发生时间** | 2025-12-17 ~ 2025-12-25 |
| **持续时间** | 约 9 天 |
| **修复 Commits** | 12 个 |

## 事故描述

流式消息的 Delta 传输机制存在多个相互关联的严重问题，导致：

1. **卡顿式流式输出**：文本不是逐字符平滑显示，而是以大块跳跃式更新（"chunky streaming"）
2. **Delta 更新丢失**：ACP 等 Provider 的增量更新完全无法显示
3. **Tool 调用参数不实时**：Anthropic 的工具调用参数无法实时流式显示
4. **Diff 视图过时**：EditToolDiff 组件在流式期间显示陈旧内容
5. **流式光标异常**：光标位置错误、结束后不消失、页面闪烁
6. **UI 闪烁**：生成完成时整个组件重新挂载导致视觉跳动

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 12-17 05:57 | 修复光标只显示在最后一个消息部分 | `ae6e43a` |
| 12-20 02:18 | 核心修复：Delta ID 处理和异步写入 | `aa707aa` |
| 12-20 02:49 | 移除过时的 message_sync 导致的卡顿 | `d497ee0` |
| 12-20 03:13 | 为已存在消息发送 message_added 初始化累加器 | `d57886f` |
| 12-20 03:19 | 移除阻止 Delta 发送的 isInActivePath 检查 | `ce91eb7` |
| 12-20 03:21 | 调整 DB 写入和 activePath 检查顺序 | `0d9d85c` |
| 12-20 14:38 | 修复快速完成时的 "Thinking..." 状态 | `3a9be75` |
| 12-24 12:02 | 防止生成完成时的页面闪烁 | `8155859` |
| 12-24 12:32 | 手动移除流式光标避免闪烁 | `ac8e21f` |
| 12-25 16:10 | 启用 Anthropic 实时工具输入流 | `53f1b69` |
| 12-25 17:42 | 修复 EditToolDiff 流式期间的内容更新 | `3f313c4` |

## 根因分析

### 问题 1: message_sync 与异步写入的竞态条件

**文件**: `electron/server.ts`

数据库写入使用 `setImmediate()` 异步执行，但周期性的 `message_sync` 却从数据库读取。这导致前端接收到**过时的数据**，覆盖了正确累积的 Delta 状态，文本"跳回"并重新累积。

```typescript
// 问题代码
// 异步写入数据库
setImmediate(() => {
    databaseService.addMessage(threadId, uiMessage, insertOptions);
});

// 但周期性同步从数据库读取（获取到旧数据！）
if (streamingDeltaTracker.shouldSync(uiMessageId)) {
    const currentMessage = databaseService.getMessageById(dbMessageId);  // 陈旧数据！
    this.broadcastThreadSync('message_sync', enrichedMessage);
}

// 修复代码 - 移除周期性 message_sync
// NOTE: Removed periodic message_sync during streaming.
// The DB write is async (setImmediate), so reading from DB here would get stale data.
// This caused the frontend to receive old state and "jump back", creating chunky streaming.
// Deltas are reliable over WebSocket (single connection = guaranteed order).
// A final message_updated is sent at the end of streaming for consistency.
```

### 问题 2: isInActivePath 检查阻止 Delta 发送

**文件**: `electron/server.ts`

新创建的助手消息在流式开始时还不在数据库的 `activePath` 中，导致所有 Delta 被跳过。

```typescript
// 问题代码
const currentActivePath = refreshActivePath();
const isInActivePath = currentActivePath.length === 0 || currentActivePath.includes(messageStorageId);

if (isStreamingUpdate) {
    if (isInActivePath) {  // 新消息还不在 activePath 中！
        const deltas = streamingDeltaTracker.computeDeltas(...);
        // Delta 永远不会被发送
    }
}

// 修复代码 - 对流式更新跳过 isInActivePath 检查
// NOTE: Skip isInActivePath check for streaming updates.
// The new assistant message may not be in DB's activePath yet, but:
// 1. This is the message currently being generated - user is waiting for it
// 2. Frontend adds it to activePathRef on message_added
// 3. The activePath check is only relevant for viewing old message versions
```

### 问题 3: Delta 累加器未初始化

**文件**: `electron/server.ts`

当消息已存在于数据库时（ACP Provider 或重试场景），后端只发送 `message_delta` 而不发送 `message_added`。前端的 deltaAccumulator 未初始化，导致 Delta 无法应用。

```typescript
// 问题代码
if (exists) {
    // 只发送 delta，没有 message_added
    const deltas = streamingDeltaTracker.computeDeltas(...);
    this.broadcastThreadSync('message_delta', deltaPayload);
}

// 修复代码 - 始终发送 message_added 以初始化累加器
// Edge case: tracker doesn't have message but DB says it exists
// This can happen with ACP providers or retries
// IMPORTANT: Frontend needs message_added to initialize deltaAccumulator
// so we must send it even if the message exists in DB
const mForBroadcast = this.extractAndPersistImages(m);
const enrichedMessage = this.enrichMessageForBroadcast(mForBroadcast);
this.broadcastThreadSync('message_added', enrichedMessage);
// Initialize delta tracking
streamingDeltaTracker.initMessage(uiMessageId, threadId);
```

### 问题 4: React 检测不到状态变化

**文件**: `src/lib/deltaAccumulator.ts`

Delta 应用后，由于部分对象被原地修改且未深克隆，React 检测不到状态变化。

```typescript
// 问题代码
applyDeltas(payload: MessageDeltaPayload): ChatMessage | null {
    // ... 修改 acc.message 的 parts
    return acc.message;  // 返回原对象，React 检测不到变化
}

// 修复代码 - 深克隆确保 React 检测到变化
if (hasChanges) {
    const clonedParts = (acc.message.message.parts || []).map(part => ({ ...part }));
    // Update accumulator's parts to the cloned array so next delta doesn't affect returned message
    acc.message = {
        ...acc.message,
        message: {
            ...acc.message.message,
            parts: clonedParts,
        },
    };
    // Return another clone for React (so React state and accumulator don't share)
    return {
        ...acc.message,
        message: {
            ...acc.message.message,
            parts: clonedParts.map(part => ({ ...part })),
        },
    };
}
```

### 问题 5: Anthropic 工具输入不实时流式

**文件**: `electron/server.ts`, `src/lib/deltaAccumulator.ts`

Anthropic Provider 缺少 Beta Header 来启用细粒度工具流式，且工具 parts 的 input/output 对象只做了浅克隆。

```typescript
// 问题代码 - 缺少必要的 Beta Header
const anthropic = createAnthropic({
    apiKey: provider.apiKey,
    baseURL: provider.baseURL || undefined,
    fetch: networkFetch,
});

// 修复代码 - 添加 fine-grained-tool-streaming header
const anthropic = createAnthropic({
    apiKey: provider.apiKey,
    baseURL: provider.baseURL || undefined,
    fetch: networkFetch,
    // Enable fine-grained tool streaming for real-time tool input updates
    headers: {
        'anthropic-beta': 'interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14',
    },
});

// 问题代码 - 浅克隆
const clonedParts = (acc.message.message.parts || []).map(part => ({ ...part }));

// 修复代码 - 深克隆工具 parts
const deepClonePart = (part: UIPart): UIPart => {
    const cloned = { ...part } as Record<string, unknown>;
    // Deep clone input object for tool parts
    if ('input' in part && part.input && typeof part.input === 'object') {
        cloned.input = { ...part.input };
    }
    // Deep clone output object for tool parts
    if ('output' in part && part.output && typeof part.output === 'object') {
        cloned.output = Array.isArray(part.output) ? [...part.output] : { ...part.output };
    }
    return cloned as UIPart;
};
```

### 问题 6: 生成完成时组件闪烁

**文件**: `src/components/ai-elements/response.tsx`, `src/components/ai-elements/response-with-citations.tsx`

Streamdown 组件的 key 包含 `isStreaming`，导致流式结束时整个组件被卸载/重新挂载，造成视觉闪烁。

```typescript
// 问题代码
<Streamdown
    key={`streamdown-${singleDollarTextMath}-${isStreaming}`}  // isStreaming 变化导致重新挂载
    className={...}
/>

// 修复代码 - 从 key 中移除 isStreaming
<Streamdown
    key={`streamdown-${singleDollarTextMath}`}
    className={cn('size-full', isStreaming && 'streaming-response', className)}
/>

// 并通过 useEffect 手动移除 streaming-response class
useEffect(() => {
    if (!isStreaming && containerRef.current) {
        const streamingEl = containerRef.current.querySelector('.streaming-response');
        if (streamingEl) {
            streamingEl.classList.remove('streaming-response');
        }
    }
}, [isStreaming]);
```

### 问题 7: EditToolDiff 内容更新检测不足

**文件**: `src/components/ai-elements/edit-tool-diff.tsx`

EditToolDiff 组件只检测行数和主题变化，未检测实际内容变化，导致流式期间 diff 视图显示陈旧内容。

```typescript
// 问题代码
const themeChanged = lastThemeRef.current !== effectiveTheme;
if (highlightedLinesRef.current.length !== newHighlightedLines.length || themeChanged) {
    // 只在行数或主题变化时更新
}

// 修复代码 - 添加内容变化检测
const lastCodeRef = useRef<string>('');
// ...
const themeChanged = lastThemeRef.current !== effectiveTheme;
const contentChanged = lastCodeRef.current !== code;
if (highlightedLinesRef.current.length !== newHighlightedLines.length || themeChanged || contentChanged) {
    highlightedLinesRef.current = newHighlightedLines;
    lastThemeRef.current = effectiveTheme;
    lastCodeRef.current = code;
    forceUpdate(n => n + 1);
}
```

### 问题 8: 流式光标显示位置错误

**文件**: `src/components/ChatMessageCard.tsx`

光标显示逻辑检查的是"最后一个 text part"或"最后一个 group"，而不是"消息的最后一个 part"。

```typescript
// 问题代码
const showCursor = isStreaming && isLastGroup;

// 修复代码 - 检查是否是消息的最后一个 part
const parts = message.message.parts || [];
const isLastMessagePart = i === parts.length - 1;
const showCursor = isStreaming && isLastMessagePart;
```

## 复现步骤

### 卡顿式流式输出
1. 发送一条消息
2. 观察助手响应的流式输出
3. 预期：逐字符平滑显示
4. 实际：文本以大块方式跳跃更新

### ACP Provider Delta 丢失
1. 配置 ACP Provider
2. 发送消息
3. 观察：流式响应完全无法显示，直到生成完成

### 工具参数不实时
1. 使用 Anthropic 模型
2. 触发工具调用（如代码编辑）
3. 观察：工具参数一次性显示而非实时流式

### 生成完成闪烁
1. 发送消息等待流式响应
2. 观察响应完成瞬间
3. 预期：平滑过渡
4. 实际：整个消息区域闪烁

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **体验降级** | 流式响应不流畅，失去"打字机效果" |
| **功能异常** | ACP Provider 用户无法看到实时响应 |
| **视觉问题** | 光标位置错误、页面闪烁 |
| **等待焦虑** | 用户不确定系统是否正在工作 |

## 经验教训

### 1. 异步操作需要考虑读写一致性

当数据库写入是异步的，任何依赖该数据的读取操作都可能获取到陈旧数据。要么确保读写同步，要么完全避免在写入期间读取。

**行动项**: 建立异步数据操作的一致性检查清单。

### 2. WebSocket 消息具有 TCP 顺序保证

单个 WebSocket 连接上的消息是有序的，不需要额外的同步机制。周期性的"恢复"同步反而可能引入问题。

**行动项**: 记录 WebSocket 可靠性特性，减少不必要的"防御性"同步。

### 3. React 状态检测需要新对象引用

React 使用浅比较检测状态变化。原地修改对象后返回相同引用，React 不会触发重渲染。嵌套对象需要深克隆。

**行动项**: 在状态更新代码 review 中添加"引用检查"项。

### 4. 组件 key 应保持稳定

将频繁变化的值放入组件 key 会导致组件频繁卸载/挂载。使用 CSS class 或 useEffect 处理状态变化更平滑。

**行动项**: 添加 ESLint 规则检测可疑的动态 key。

### 5. 第三方 API 功能需要正确的 Header

Anthropic 的细粒度工具流式需要特定的 Beta Header。新功能上线前需仔细阅读 API 文档。

**行动项**: 为每个 Provider 维护功能启用 Header 清单。

## 预防措施

### 短期

- [ ] 添加流式性能的自动化测试（测量每秒更新次数）
- [ ] 添加 Delta 累加器的单元测试
- [ ] 监控前端收到的"跳回"事件数量

### 中期

- [ ] 重构流式更新为单向数据流：后端 -> Delta -> 前端
- [ ] 实现 Delta 可视化调试工具
- [ ] 添加流式体验的 E2E 测试

### 长期

- [ ] 考虑使用专门的流式状态管理库
- [ ] 实现流式更新的性能 Dashboard
- [ ] 建立 Provider 功能矩阵文档

## 架构改进建议

### 流式更新数据流

```
             ┌─────────────────────────────────────────────────────┐
             │                    Backend                          │
             │  ┌──────────┐    ┌──────────┐    ┌──────────────┐   │
             │  │ AI SDK   │ -> │ Delta    │ -> │ WebSocket    │   │
             │  │ Stream   │    │ Tracker  │    │ Broadcast    │   │
             │  └──────────┘    └──────────┘    └──────┬───────┘   │
             │                       │                  │          │
             │                       v                  │          │
             │              ┌──────────────┐            │          │
             │              │   Database   │            │          │
             │              │ (async write)│            │          │
             │              └──────────────┘            │          │
             └──────────────────────────────────────────┼──────────┘
                                                        │
                                                        v
             ┌──────────────────────────────────────────┴──────────┐
             │                    Frontend                         │
             │  ┌──────────────┐    ┌──────────┐    ┌──────────┐   │
             │  │    Delta     │ -> │  React   │ -> │   UI     │   │
             │  │ Accumulator  │    │  State   │    │ Render   │   │
             │  └──────────────┘    └──────────┘    └──────────┘   │
             │                                                     │
             │  关键点:                                              │
             │  1. Delta 直接发送，不等待 DB                          │
             │  2. 累加器深克隆确保 React 检测变化                      │
             │  3. 组件 key 保持稳定避免重挂载                          │
             └─────────────────────────────────────────────────────┘
```

## 相关文档

- `electron/server.ts` - 后端流式处理和 Delta 计算
- `src/lib/deltaAccumulator.ts` - 前端 Delta 累积逻辑
- `src/components/ChatLayout.tsx` - WebSocket 消息处理
- `src/components/ai-elements/response.tsx` - 流式渲染组件
- `src/components/ChatMessageCard.tsx` - 消息卡片和光标逻辑
