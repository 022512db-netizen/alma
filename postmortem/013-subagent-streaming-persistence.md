# Postmortem: Subagent 流式传输和持久化问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-013 |
| **严重级别** | P1 - 高 (数据丢失) |
| **影响范围** | 使用 Task 工具（子代理）的用户 |
| **发生时间** | 2026-01-04 |
| **持续时间** | 约 21 小时 |
| **修复 Commits** | 9 个 |

## 事故描述

Subagent（子代理）的流式传输和数据库持久化存在一系列相互关联的 bug：

1. **流式内容刷新后消失**：刷新页面后子代理内容丢失
2. **切换线程后流式停止**：切换到其他线程再切回，流式更新停止
3. **完成后内容消失**：子代理在流式传输时可见，完成后消失
4. **权限检查阻止子代理工具**：子代理需要用户批准每个工具
5. **Delta 更新静默丢失**：竞态条件导致流式更新被丢弃

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 00:49 | 子代理工具绕过权限检查 | `f568cc9` |
| 19:37 | 刷新页面后恢复流式 | `95fdde3` |
| 19:44 | 切换线程后恢复流式状态 | `6ceaf21` |
| 20:04 | 总是更新 deltaAccumulator | `8c15df8` |
| 20:15 | 修复 activePathRef 竞态条件 | `5416d99` |
| 20:31 | 立即添加消息到状态 | `125b054` |
| 21:02 | 使用内存累加器进行 DB 持久化 | `cff4a40` |
| 21:07 | 保存 finalMessage | `5fe36c0` |
| 21:17 | 使用正确的数据库 ID 格式 | `2bc6024` |

## 根因分析

### 问题分类

```
1. 权限系统问题 (1 commit)
2. 前端状态恢复 (2 commits)
3. 消息流竞态条件 (3 commits)
4. 后端数据库持久化 (3 commits)
```

### 问题 1: 权限系统阻止子代理 (`f568cc9`)

**文件**: `electron/tools/agentExecutor.ts`

**问题**：子代理执行时 `toolPermissionManager` 上下文仍然激活，导致每个工具调用都需要用户批准。

**修复**：执行子代理时临时清除权限上下文：

```typescript
// 保存并清除权限上下文，让子代理工具绕过权限检查
const savedPermissionContext = toolPermissionManager.getContext();
toolPermissionManager.setContext(null);
try {
    // 子代理执行
} finally {
    // 恢复权限上下文
    toolPermissionManager.setContext(savedPermissionContext);
}
```

### 问题 2: 页面刷新后流式停止 (`95fdde3`)

**文件**: `src/lib/subagentAccumulator.ts`

**问题**：刷新页面后内存累加器状态丢失。`applyDeltas()` 方法在收到未知 taskId 的 delta 时只是警告并返回。

**修复**：从 delta 上下文创建新的累加器：

```typescript
if (!acc) {
    console.log(`Task ${context.taskId} not found, creating from delta context`);
    const newAcc: SubagentAccumulatorState = {
        taskId: context.taskId,
        message: {
            id: context.subagentMessageId,
            role: 'assistant',
            parts: [],
        },
        // ... 其他字段
        isStreaming: true,
    };
    this.accumulators.set(context.taskId, newAcc);
    acc = newAcc;
}
```

### 问题 3: 切换线程后流式停止 (`6ceaf21`, `8c15df8`)

**文件**: `src/components/ChatLayout.tsx`, `src/lib/subagentAccumulator.ts`

**问题**：
1. 累加器状态没有存储 `threadId`，无法按线程过滤
2. 切换线程时无条件清除子代理消息
3. 后台线程的 delta 被完全丢弃

**关键模式**：**总是更新累加器，只过滤 UI 更新**

```typescript
// 总是初始化累加器（切换线程时保持状态）
subagentAccumulator.initMessage(payload);

// 只为当前线程更新 React 状态
if (payload.context.threadId !== threadId) return;
```

切换回线程时恢复流式子代理：

```typescript
if (threadId) {
    const streamingSubagents = subagentAccumulator.getStreamingSubagentsByThread(threadId);
    if (streamingSubagents.length > 0) {
        const restoredMap = new Map();
        for (const subagent of streamingSubagents) {
            restoredMap.set(subagent.taskId, subagent);
        }
        setSubagentMessages(restoredMap);
    }
}
```

### 问题 4: 主消息流竞态条件 (`5416d99`, `125b054`)

**文件**: `src/components/ChatLayout.tsx`

**问题**：经典的异步竞态条件：

```
1. message_added 事件到达，新消息 ID 添加到 activePathRef
2. 异步调用 getThread()
3. message_delta 事件开始到达
4. getThread() 返回 **过时数据**（不包含新消息）
5. activePathRef 被过时的消息 ID 覆盖
6. 后续 message_delta 被过滤（消息 ID 不在 activePathRef 中）
7. 消息在状态中不存在，findIndex() 返回 -1
```

**初始修复** (`5416d99`)：保留新消息 ID：

```typescript
const fetchedIds = thread.messages.map(m => m.id);
if (!fetchedIds.includes(newMessage.id)) {
    fetchedIds.push(newMessage.id);
}
activePathRef.current = fetchedIds;
```

**最终修复** (`125b054`)：完全移除 `getThread()` 调用，直接使用事件中的数据：

```typescript
// 立即添加消息到 React 状态
setCurrentThread(prevThread => {
    if (!prevThread) return prevThread;

    // 检查消息是否已存在（避免重复）
    if (prevThread.messages.some(m => m.id === newMessage.id)) {
        return prevThread;
    }

    return {
        ...prevThread,
        messages: [...prevThread.messages, messageWithSlotId],
    };
});
```

这消除了 54 行代码和整个竞态条件。

### 问题 5: 后端数据库持久化 (`cff4a40`, `5fe36c0`, `2bc6024`)

**文件**: `electron/server.ts`

**问题**：
1. 无序列号追踪 - delta 可能乱序到达
2. 竞态条件 - delta 可能在初始消息保存前到达
3. 未使用 finalMessage - 完整消息被丢弃
4. 数据库 ID 格式错误 - `updateMessageContent` 静默失败

**修复 1** (`cff4a40`)：内存累加器 + 序列号验证

```typescript
private subagentAccumulators = new Map<string, {
    message: { id: string; role: 'assistant'; parts: any[] };
    parentToolCallId: string;
    lastSeq: number;
}>();

// 按顺序排序并应用 delta
const sorted = [...deltaPayload.deltas].sort((a, b) => a.seq - b.seq);
for (const delta of sorted) {
    // 跳过已应用的
    if (delta.seq <= acc.lastSeq) continue;
    // 跳过乱序的
    if (acc.lastSeq > 0 && delta.seq > acc.lastSeq + 1) continue;

    this.applyDeltaToPartsArray(acc.message.parts, delta);
    acc.lastSeq = delta.seq;
}
```

**修复 2** (`5fe36c0`)：保存 finalMessage

```typescript
if (eventType === 'subagent_message_completed') {
    const completedPayload = payload as SubagentStreamPayload;

    // 使用 payload 中的 finalMessage（包含完整消息）
    if (completedPayload.finalMessage && completedPayload.context.parentToolCallId) {
        databaseService.updateMessageContent(subagentMessageId, completedPayload.finalMessage);
    }
    this.subagentAccumulators.delete(subagentMessageId);
}
```

**修复 3** (`2bc6024`)：使用正确的数据库 ID 格式

```typescript
// 数据库 ID 格式是 {threadId}--{uiMessage.id}
// 错误
databaseService.updateMessageContent(accKey, acc.message);

// 正确
const dbMessageId = `${threadId}--${accKey}`;
databaseService.updateMessageContent(dbMessageId, acc.message);
```

## 关键模式总结

### 模式 1: 总是更新累加器，过滤 UI 更新

```typescript
// 总是更新内存累加器（线程切换时保持状态）
accumulator.applyDelta(payload);

// 只在查看此线程时更新 React 状态
if (payload.threadId !== currentThreadId) return;
setMessages(...);
```

### 模式 2: 从上下文创建累加器

```typescript
if (!acc) {
    acc = createAccumulatorFromContext(context);
    this.accumulators.set(key, acc);
}
```

### 模式 3: 避免事件处理器中的异步调用

`getThread()` 调用是根本性的缺陷。数据已经在事件中可用 - 直接使用它。

### 模式 4: 数据库 ID 格式一致性

数据库 ID 遵循 `{threadId}--{messageId}` 格式。所有数据库操作必须正确构造此格式。

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **数据丢失** | 子代理内容在完成/刷新后消失 |
| **UI 冻结** | 流式更新随机停止 |
| **导航损坏** | 切换线程丢失流式状态 |
| **子代理阻塞** | 需要手动批准每个工具 |

## 经验教训

### 1. 事件处理器中避免异步调用

`getThread()` 调用引入了整个竞态条件类别。事件数据已经可用 - 直接使用它。

**行动项**: 审查所有 WebSocket 处理器中的异步调用。

### 2. 总是更新，选择性显示

后台线程的数据应该继续更新，只有 UI 渲染应该按当前线程过滤。

**行动项**: 建立此模式为所有流式数据的标准。

### 3. 数据库 ID 格式需要类型安全

`{threadId}--{messageId}` 格式应该由类型系统强制执行，而非靠开发者记忆。

**行动项**: 创建类型安全的数据库 ID 构造函数。

### 4. 序列号验证是必要的

流式 delta 可能乱序到达。序列号验证防止数据损坏。

**行动项**: 为所有流式协议添加序列号。

## 预防措施

### 短期

- [ ] 添加子代理流式的集成测试
- [ ] 添加线程切换场景的测试
- [ ] 实现数据库 ID 的类型安全构造

### 长期

- [ ] 重构为事件驱动状态机
- [ ] 实现流式数据的统一累加器模式
- [ ] 添加流式健康监控

## 相关文档

- `src/components/ChatLayout.tsx` - 前端状态管理
- `src/lib/subagentAccumulator.ts` - 子代理累加器
- `electron/server.ts` - 后端流处理
- `electron/tools/agentExecutor.ts` - 子代理执行
