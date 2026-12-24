# Postmortem: 聊天流式处理和工具执行优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-087 |
| **严重级别** | P2 - 中等 (用户体验和功能可靠性问题) |
| **影响范围** | 所有使用流式聊天和长时间工具执行的用户 |
| **发生时间** | 2026-03-02 22:04 ~ 2026-03-02 22:43 |
| **持续时间** | 约 39 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

系统在处理流式聊天和工具执行时存在三个关键问题：

1. **流不合理中断**：60秒流不活动超时在长时间工具执行期间触发，导致整个生成过程被中止，特别影响使用WebSearch的子代理和Bash工具的长时间任务
2. **工具状态滞后**：工具运行面板只在初始加载时获取数据，不监听WebSocket事件，导致工具调用状态显示过时信息，用户无法看到实时进展
3. **自动滚动干扰**：在工具流式输出期间，基于距离的自动滚动恢复逻辑会在用户上滑后因内容快速增长而错误地重新激活，与用户的滚动意图冲突

这些问题严重影响了用户在使用复杂AI功能时的体验，导致任务中断和界面行为不可预测。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-02 22:04 | 修复流不活动超时在工具执行期间暂停 | `47406918` |
| 03-02 22:39 | 修复工具面板订阅WebSocket事件实时更新 | `e6a48b4e` |
| 03-02 22:43 | 修复流式处理期间防止过早自动滚动恢复 | `799b53fa` |

## 根因分析

### 问题 1: 流不活动超时在工具执行期间错误触发

**文件**: `electron/server.ts`

**问题**：流不活动超时设计用于检测LLM流式传输停滞，但在长时间工具执行期间也会触发，导致整个生成过程被中止。工具执行可能需要几分钟甚至更长时间，不应受到为LLM流设计的60秒超时限制。

```typescript
// 问题代码
async function* withInactivityTimeout<T>(source: AsyncIterable<T>, timeoutMs: number, abortController: AbortController, label: string): AsyncGenerator<T> {
    let timer: ReturnType<typeof setTimeout> | null = null;
    
    const resetTimer = () => {
        if (timer) clearTimeout(timer);
        timer = setTimeout(() => {
            timedOut = true;
            abortController.abort();
        }, timeoutMs);
    };
    
    // 超时逻辑不区分LLM流式传输和工具执行状态
}
```

**修复**：添加智能暂停机制，当检测到工具处于执行状态时自动暂停超时计时器，并提供外部重置接口供子代理和Bash工具流式传输使用。

```typescript
// 修复代码
async function* withInactivityTimeout<T>(
    source: AsyncIterable<T>,
    timeoutMs: number,
    abortController: AbortController,
    label: string,
    options?: InactivityTimeoutOptions<T>
): AsyncGenerator<T> {
    let paused = false;
    
    const pauseTimer = () => {
        paused = true;
        clearTimer();
    };
    
    const resetTimer = () => {
        clearTimer();
        if (paused) return; // 暂停时不启动计时器
        timer = setTimeout(() => {
            timedOut = true;
            abortController.abort();
        }, timeoutMs);
    };
    
    // 工具执行期间暂停计时器，完成后恢复
    if (options?.shouldPauseTimer?.(item)) {
        pauseTimer();
    } else {
        resumeTimer();
    }
}
```

### 问题 2: 工具面板状态数据陈旧

**文件**: `src/components/tools/ToolRunsPanel.tsx`

**问题**：工具运行面板只使用SWR获取一次线程数据，从不重新验证，导致工具调用状态始终显示初始状态，用户无法看到实时进展。

```typescript
// 问题代码
const { data: currentThread } = useSWR(threadId ? `thread-tools-${threadId}` : null, () => fetchThread(threadId!), {
    revalidateOnFocus: false,
    revalidateOnReconnect: false,
    dedupingInterval: 1000,
    keepPreviousData: true,
});
// 没有WebSocket事件监听，数据永远不会更新
```

**修复**：订阅chatThreadManager的广播事件，在相关事件触发时重新验证SWR数据，为流式更新添加节流机制。

```typescript
// 修复代码
const { data: currentThread, mutate } = useSWR(/* ... */);

useEffect(() => {
    const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
        // 结构性变化立即刷新
        if (message.type === 'message_added' || message.type === 'thread_updated' || message.type === 'generation_completed') {
            const msgThreadId = data.threadId || data.id;
            if (msgThreadId === threadId) {
                mutate(); // 触发SWR重新验证
            }
        }
        
        // 流式增量更新使用节流刷新
        if (message.type === 'message_delta') {
            if (data.threadId === threadId) {
                throttledRefresh();
            }
        }
    });
    
    return unsubscribe;
}, [threadId, mutate]);
```

### 问题 3: 自动滚动在流式传输期间过早恢复

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：基于距离的自动滚动恢复逻辑在工具快速输出内容时（如Bash工具流式传输）会错误地重新激活，因为虚拟列表的内部滚动调整会使视口暂时接近底部，与用户的滚动意图冲突。

```typescript
// 问题代码
if (autoScrollSuspendedRef.current) {
    // 检查用户是否已经返回到接近底部的位置
    const dist = vlist.scrollSize - vlist.scrollOffset - vlist.viewportSize;
    if (dist <= AT_BOTTOM_THRESHOLD && !userScrollingRef.current) {
        autoScrollSuspendedRef.current = false;
        // 自动恢复滚动 - 但可能与用户意图冲突
    }
}
```

**修复**：移除基于距离的自动恢复机制，只通过明确的用户手势（滚动到底部或点击滚动到底部按钮）恢复自动滚动。

```typescript
// 修复代码
if (autoScrollSuspendedRef.current) {
    // 不基于距离自动恢复 - 之前的 AT_BOTTOM_THRESHOLD 检查会在用户只是
    // 轻微上滑时过早取消暂停，或者当快速内容增长（如Bash工具流式输出）
    // 导致VList的内部滚动调整使视口暂时位于底部附近时过早恢复。
    // 恢复现在只通过明确的用户手势：滚动到底部（handleScroll）
    // 或点击滚动到底部按钮（scrollToBottom()）。
    animationFrameId = requestAnimationFrame(checkAndScroll);
    return;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `47406918` | **核心修复**：流不活动超时在工具执行期间暂停，增加外部重置机制，延长看门狗到4小时 |
| `e6a48b4e` | 工具面板订阅WebSocket事件实现实时状态更新，添加节流机制 |
| `799b53fa` | 移除基于距离的自动滚动恢复，只允许明确用户手势恢复 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **任务中断** | 高 | 长时间工具执行被60秒超时错误中止 |
| **状态可见性缺失** | 中 | 工具执行进度和状态无法实时查看 |
| **界面行为不一致** | 中 | 自动滚动在流式输出时行为不可预测 |
| **用户体验下降** | 中 | 需要手动刷新才能看到工具状态更新 |

## 经验教训

### 1. 超时机制需要上下文感知

不同类型的操作需要不同的超时策略。LLM流式传输的超时不应该影响工具执行，这两者有完全不同的时间特征。应该设计状态感知的超时机制，能够根据当前操作类型动态调整行为。

**行动项**: 建立分层超时策略，为不同操作类型设置相应的超时规则和暂停条件。

### 2. 实时数据需要事件驱动更新

依赖一次性数据获取的组件在动态系统中会快速过时。对于显示实时状态的组件，必须订阅相关的数据变更事件，而不是依赖用户手动刷新或定时轮询。

**行动项**: 审查所有显示动态数据的组件，确保它们都正确订阅了相关的WebSocket事件。

### 3. 用户界面行为应该明确可预测

自动化的界面行为（如自动滚动）在与用户意图冲突时会造成困扰。应该优先考虑用户的明确操作，避免基于启发式的自动行为，特别是在动态内容更新的场景中。

**行动项**: 制定UI自动化行为的设计原则，确保自动化不与用户意图冲突。

## 预防措施

### 短期

- [ ] 添加长时间工具执行场景的集成测试
- [ ] 审查所有使用SWR但可能需要实时更新的组件
- [ ] 验证其他超时机制是否存在类似的上下文盲目性问题

### 长期

- [ ] 设计统一的实时数据更新框架，自动处理WebSocket事件订阅
- [ ] 实现分层超时管理系统，支持基于操作类型的动态超时策略
- [ ] 建立UI行为一致性指南和测试框架

## 架构建议

### 推荐的超时管理模式

```
请求处理
    │
    ├─ LLM流式传输
    │       │
    │       └─ 短超时(60s) + 工具执行时暂停
    │
    ├─ 工具执行
    │       │
    │       └─ 长超时(无限制) + 进度心跳
    │
    └─ 全局看门狗
            │
            └─ 极长超时(4小时) + 强制中止
```

### 实时数据同步模式

```
组件挂载
    │
    ├─ 初始数据获取 (SWR)
    │
    ├─ WebSocket事件订阅
    │       │
    │       ├─ 结构性变化 → 立即刷新
    │       │
    │       └─ 增量变化 → 节流刷新
    │
    └─ 组件卸载时清理订阅
```

## 相关文档

- `electron/server.ts` - 流超时管理和工具执行上下文
- `src/components/tools/ToolRunsPanel.tsx` - 工具状态实时更新
- `src/components/VirtualizedMessageList.tsx` - 自动滚动行为控制
- `src/lib/newChatThreads.ts` - 聊天线程管理和事件广播
- `src/types/chat.ts` - WebSocket广播消息类型定义