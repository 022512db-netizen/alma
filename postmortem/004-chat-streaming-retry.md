# Postmortem: Chat 消息流和重试问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-004 |
| **严重级别** | P1 - 高 (核心功能不稳定) |
| **影响范围** | 所有用户的聊天功能 |
| **发生时间** | 2026-01-07 ~ 2026-01-09 |
| **持续时间** | 约 48 小时 |
| **修复 Commits** | 6 个 |

## 事故描述

聊天消息的流式传输和重试功能存在多个互相关联的 bug，导致：

1. **重复消息**：重试后出现重复的消息
2. **空白流式内容**：流式消息显示空白
3. **残留消息**：重试后旧的消息内容仍然可见
4. **闪烁问题**：重试错误时旧消息短暂重现
5. **渲染循环**：线程切换时的无限重渲染
6. **空响应无处理**：LLM 返回空流时静默失败

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-07 02:08 | 核心修复：消息替换和竞态条件 | `6e742f5` |
| 01-07 02:52 | 依赖稳定化和消息截断 | `336445d` |
| 01-07 03:05 | 重试错误状态修复 | `0ce34a6` |
| 01-07 04:27 | 滚动效果依赖循环修复 | `a839301` |
| 01-08 02:05 | 乐观更新深度不匹配修复 | `e56bdbb` |
| 01-09 01:45 | 空流自动重试 | `f08958c` |

## 根因分析

### 问题 1: 消息替换逻辑缺失

**文件**: `src/components/ChatLayout.tsx`

`message_added` WebSocket 处理器简单地追加新消息，没有检查是否应该替换具有相同 `slotId` 的现有消息。

```typescript
// 问题代码
case 'message_added':
    setCurrentThread(prev => ({
        ...prev,
        messages: [...prev.messages, newMessage]  // 总是追加
    }));

// 修复代码
case 'message_added':
    const existingSlotIndex = prevThread.messages.findIndex(
        m => m.metadata?.slotId === newSlotId && m.id !== newMessage.id
    );
    if (existingSlotIndex !== -1) {
        // 替换而不是追加
        const updatedMessages = prevThread.messages.slice(0, existingSlotIndex);
        updatedMessages.push(newMessage);
        return { ...prevThread, messages: updatedMessages };
    }
```

### 问题 2: 流式 Delta 竞态条件

`message_delta` 事件可能在 `message_added` 之前到达，导致 delta 更新被丢弃。

```typescript
// 问题代码
case 'message_delta':
    const msgIndex = messages.findIndex(m => m.id === delta.messageId);
    if (msgIndex === -1) return;  // Delta 被丢弃！

// 修复代码
case 'message_delta':
    const msgIndex = messages.findIndex(m => m.id === delta.messageId);
    if (msgIndex === -1) {
        // 消息还不存在 - 先添加它
        messages.push(createMessageFromDelta(delta));
    }
```

### 问题 3: useEffect 依赖不稳定

**文件**: `src/pages/Chat.tsx`

滚动效果的依赖数组包含 `currentThread?.messages`，这是一个**不稳定的数组引用**，每次渲染都会变化。

```typescript
// 问题代码
useEffect(() => {
    // 滚动逻辑
}, [threadId, currentThread?.messages]);  // messages 引用每次都变

// 修复代码
const messagesLength = currentThread?.messages?.length ?? 0;
useEffect(() => {
    // 滚动逻辑
}, [threadId, messagesLength]);  // 使用稳定的长度值
```

### 问题 4: 自引用依赖

滚动效果设置 `threadContentReady` 但也将其包含在依赖数组中，创建了渲染循环。

```typescript
// 问题代码
useEffect(() => {
    setThreadContentReady(true);  // 设置状态
}, [threadId, threadContentReady]);  // 又依赖这个状态！

// 修复代码
useEffect(() => {
    setThreadContentReady(true);
// eslint-disable-next-line react-hooks/exhaustive-deps
}, [threadId, messagesLength]);  // 移除 threadContentReady
```

### 问题 5: 重试错误时过早清除状态

```typescript
// 问题代码
catch (error) {
    setRetryingMessageId(null);  // 立即清除
    // 这导致旧消息在错误处理前闪回
}

// 修复代码
catch (error) {
    // 不在这里清除 - 让 useEffect 在消息替换后处理
}
```

### 问题 6: 乐观更新深度不匹配

前端使用 `thread.messages.length` 计算深度，后端使用 `activePath.length`。当这两个值不同步时，乐观消息替换失败。

```typescript
// 问题代码
const optimisticIndex = messages.findIndex(
    m => m.id.startsWith('optimistic-') && m.metadata?.depth === newDepth
);

// 修复代码 - 添加基于角色的后备匹配
let optimisticIndex = messages.findIndex(
    m => m.id.startsWith('optimistic-') && m.metadata?.depth === newDepth
);
if (optimisticIndex === -1) {
    // 后备：按角色匹配
    optimisticIndex = messages.findLastIndex(
        m => m.id.startsWith('optimistic-') && m.message.role === newMessage.message.role
    );
}
```

### 问题 7: LLM 空流未处理

LLM 偶尔返回空的流响应，但系统没有处理这种情况。

```typescript
// 修复代码
if (streamLoopIterationCount === 0 && !abortController.signal.aborted) {
    throw new Error('LLM_EMPTY_STREAM');
}

// 添加自动重试
const MAX_RETRIES = 3;
while (retryCount < MAX_RETRIES) {
    try {
        await executeGeneration();
        return;
    } catch (error) {
        if (error.message === 'LLM_EMPTY_STREAM') {
            retryCount++;
            await sleep(500);
            continue;
        }
        throw error;
    }
}
```

## 复现步骤

### 重复消息
1. 发送消息，等待响应
2. 点击重试按钮
3. 观察：出现两条助手消息

### 空白流式内容
1. 发送消息
2. 观察：流式响应显示空白（delta 在 message_added 前到达）

### 渲染循环
1. 有两个线程
2. 快速在它们之间切换
3. 观察：CPU 使用率飙升，UI 卡顿

## 修复方案

### 消息替换策略

实现多层匹配策略：

```typescript
function findMessageToReplace(messages, newMessage) {
    // 1. 优先：按 slotId 匹配
    let index = messages.findIndex(m =>
        m.metadata?.slotId === newMessage.metadata?.slotId
    );

    // 2. 后备：按深度匹配乐观消息
    if (index === -1) {
        index = messages.findIndex(m =>
            m.id.startsWith('optimistic-') &&
            m.metadata?.depth === newMessage.metadata?.depth
        );
    }

    // 3. 最后后备：按角色匹配乐观消息
    if (index === -1) {
        index = messages.findLastIndex(m =>
            m.id.startsWith('optimistic-') &&
            m.message.role === newMessage.message.role
        );
    }

    return index;
}
```

### 稳定的 useEffect 依赖

```typescript
// 使用派生的原始值而不是对象引用
const messagesLength = messages?.length ?? 0;
const lastMessageId = messages?.[messages.length - 1]?.id;

useEffect(() => {
    // 效果逻辑
}, [messagesLength, lastMessageId]);  // 稳定的依赖
```

### 防御性空流处理

```typescript
async function streamWithRetry(options) {
    const MAX_RETRIES = 3;
    let lastError;

    for (let i = 0; i < MAX_RETRIES; i++) {
        try {
            const result = await stream(options);
            if (result.iterationCount === 0) {
                throw new Error('EMPTY_STREAM');
            }
            return result;
        } catch (error) {
            lastError = error;
            if (error.message === 'EMPTY_STREAM') {
                await sleep(500 * (i + 1));  // 指数退避
                continue;
            }
            throw error;
        }
    }

    throw lastError;
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始实现 | 未考虑消息替换场景 |
| 乐观更新 | 前后端深度计算不一致 |
| useEffect | 对 React 依赖规则理解不足 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6e742f5` | slotId 替换逻辑，delta 竞态处理 |
| `336445d` | 稳定 useEffect 依赖，消息截断 |
| `0ce34a6` | 移除过早的状态清除 |
| `a839301` | 移除自引用依赖 |
| `e56bdbb` | 添加角色后备匹配 |
| `f08958c` | 空流自动重试 |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能异常** | 重复消息、空白内容 |
| **性能问题** | 渲染循环导致 UI 卡顿 |
| **用户困惑** | 闪烁、残留内容 |
| **静默失败** | 空流没有反馈 |

## 经验教训

### 1. 乐观 UI 需要健壮的匹配逻辑

乐观更新模式需要多层匹配策略来处理各种边缘情况。单一匹配条件（如深度）容易在前后端不同步时失败。

**行动项**: 建立乐观更新的最佳实践文档。

### 2. React useEffect 依赖要仔细审查

- 避免在依赖数组中使用对象/数组引用
- 避免包含效果内部设置的状态
- 使用 eslint-plugin-react-hooks 但理解何时需要覆盖

**行动项**: 添加自定义 ESLint 规则检测常见的依赖问题。

### 3. WebSocket 消息可能乱序到达

设计消息处理逻辑时必须假设消息可能以任意顺序到达。添加消息时应检查是否已有相关的增量更新。

**行动项**: 实现消息排序/重组机制。

### 4. LLM 响应需要防御性处理

LLM API 可能返回意外的响应（空流、截断等）。添加自动重试和用户友好的错误处理。

**行动项**: 建立 LLM API 错误处理规范。

## 预防措施

### 短期

- [ ] 添加消息流的单元测试
- [ ] 添加 useEffect 依赖的 lint 规则
- [ ] 添加空流重试的指标监控

### 长期

- [ ] 重构消息状态管理为统一的状态机
- [ ] 实现前后端消息同步验证
- [ ] 添加 E2E 测试覆盖重试场景

## 状态机设计建议

```
                    ┌─────────────────┐
                    │     IDLE        │
                    └────────┬────────┘
                             │ 用户发送消息
                             ▼
                    ┌─────────────────┐
                    │   OPTIMISTIC    │ ← 显示乐观消息
                    └────────┬────────┘
                             │ 收到 message_added
                             ▼
                    ┌─────────────────┐
                    │   STREAMING     │ ← 处理 delta 更新
                    └────────┬────────┘
                             │ 流完成
                             ▼
                    ┌─────────────────┐
                    │   COMPLETED     │
                    └────────┬────────┘
                             │ 用户点击重试
                             ▼
                    ┌─────────────────┐
                    │   RETRYING      │ ← 替换现有消息
                    └────────┴────────┘
```

## 相关文档

- `src/components/ChatLayout.tsx` - 消息状态管理
- `src/pages/Chat.tsx` - 聊天页面逻辑
- `electron/server.ts` - 后端流处理
