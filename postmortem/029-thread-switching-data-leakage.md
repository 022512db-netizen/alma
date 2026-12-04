# Postmortem: 线程切换数据泄露问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-029 |
| **严重级别** | P0 - 严重 (数据安全和状态污染问题) |
| **影响范围** | 所有在 AI 生成期间切换聊天线程的用户 |
| **发生时间** | 2026-01-10 ~ 2026-01-11 |
| **持续时间** | 约 26 小时 |
| **修复 Commits** | 4 个 |

## 事故描述

当用户在 AI 正在生成响应、执行工具或处理子代理任务时切换到另一个聊天线程，会发生严重的跨线程数据泄露和状态污染问题：

1. **全局ID冲突**：使用全局计数器生成ID导致不同线程的消息和请求产生重复ID
2. **权限请求丢失**：线程切换时权限请求被错误过滤丢失或显示在错误线程中
3. **子代理消息错位**：Task工具的子代理消息在线程未完全加载时被错误过滤
4. **Todo项目跨线程显示**：一个对话的实时todo项目出现在另一个对话中
5. **UI状态残留**：线程切换时出现内容闪烁和状态未正确重置

这是一个涉及**数据安全**的严重问题，用户可能会看到属于其他线程的敏感信息，工具执行权限可能在错误的上下文中被处理。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-10 14:51 | 修复UI闪烁和状态重置 | `59ab76f` |
| 01-10 16:22 | **主要修复**：跨线程数据隔离 | `e30fbb5` |
| 01-10 16:27 | 修复子代理消息过滤时机 | `1e654bd` |
| 01-11 16:16 | 修复实时todo泄漏 | `9b9c73b` |

## 根因分析

### 问题 1: 全局ID计数器导致ID冲突

**文件**: `electron/anthropic-api.ts`, `electron/google-anthropic-proxy.ts`, `electron/responses-api.ts`

**问题**：使用全局计数器生成唯一ID，在多线程并发场景下会产生重复ID，导致消息和请求错误关联。

```typescript
// 问题代码
let idCounter = 0;
function generateUniqueId(prefix: string): string {
    idCounter++;
    return `${prefix}_${Date.now().toString(36)}_${idCounter.toString(36)}`;
}
```

**修复**：使用`crypto.randomUUID()`替代全局计数器，确保ID的全局唯一性。

```typescript
// 修复代码
import { randomUUID } from 'node:crypto';

function generateUniqueId(prefix: string): string {
    // Use crypto.randomUUID for truly unique IDs without global state
    return `${prefix}_${randomUUID()}`;
}
```

### 问题 2: 权限管理器使用全局上下文

**文件**: `electron/tools/permissionManager.ts`

**问题**：权限管理器使用全局变量`currentContext`存储执行上下文，线程切换时上下文被覆盖，导致权限请求关联到错误的线程。

```typescript
// 问题代码
private currentContext: ToolExecutionContext | null = null;

setContext(context: ToolExecutionContext | null): void {
    this.currentContext = context;
}

getContext(): ToolExecutionContext | null {
    return this.currentContext;
}
```

**修复**：使用`toolHooksContext` (AsyncLocalStorage) 获取上下文，实现真正的线程隔离。

```typescript
// 修复代码
async requestPermission(toolName: string, toolCallId: string, input: unknown, title?: string, description?: string): Promise<PermissionResult> {
    // Get context from AsyncLocalStorage for proper isolation during concurrent requests
    const context = toolHooksContext.getContext();

    if (!context?.threadId || !context?.messageId) {
        console.warn('[PermissionManager] No execution context set, auto-approving permission request');
        return { approved: true };
    }

    const isAutoApproved = this.autoApproveThreads.has(context.threadId);
    // ... rest of the implementation using context instead of this.currentContext
}
```

### 问题 3: WebSocket权限请求过早过滤

**文件**: `src/pages/Chat.tsx`

**问题**：WebSocket处理器在接收权限请求时立即按当前线程ID过滤，导致用户切换线程时请求被丢弃。

```typescript
// 问题代码（推断出的原始实现）
ws.on('permission_request', (data) => {
    if (data.threadId !== currentThreadId) return; // 其他线程的请求被丢弃
    setPermissionRequests(prev => [...prev, data]);
});
```

**修复**：存储所有线程的权限请求，在渲染时过滤当前线程的请求。

```typescript
// 修复代码
// Remove threadId filtering from permission_request/permission_decision
// WebSocket handlers to ensure requests are captured regardless of
// current active thread

// Store permission requests for ALL threads in Chat.tsx and filter by
// threadId when rendering, preventing loss of requests on thread switch
```

### 问题 4: Todo状态使用全局线程ID

**文件**: `electron/tools/todoState.ts`

**问题**：使用全局变量`currentThreadId`管理todo状态，线程切换时状态会混乱。

```typescript
// 问题代码
// Current thread ID for associating todos with threads
let currentThreadId: string | null = null;

export function setCurrentThreadId(threadId: string | null): void {
    currentThreadId = threadId;
}

export function getCurrentThreadId(): string | null {
    return currentThreadId;
}
```

**修复**：使用`toolHooksContext`获取线程ID，确保每个异步操作获得正确的线程上下文。

```typescript
// 修复代码
export function getCurrentThreadId(): string | null {
    return toolHooksContext.getContext()?.threadId ?? null;
}

export function getTodos(): TodoItem[] {
    const threadId = toolHooksContext.getContext()?.threadId;
    if (threadId) {
        return todosByThread.get(threadId) ?? [];
    }
    return [];
}
```

### 问题 5: 子代理消息过滤时机不当

**文件**: `src/components/ChatLayout.tsx`

**问题**：在线程消息未完全加载时就进行`parentMessageId`验证，导致合法的子代理消息被错误过滤。

```typescript
// 问题代码
const currentMessageIds = new Set(currentThread?.messages.map(m => m.id) ?? []);
const validSubagents = accumulatorSubagents.filter(s => {
    const isValid = currentMessageIds.has(s.parentMessageId);
    if (!isValid) {
        console.warn('[ChatLayout] Filtering out subagent with invalid parentMessageId:', s.taskId, s.parentMessageId);
    }
    return isValid;
});
```

**修复**：只在消息已加载时进行过滤，避免在加载过程中错误丢弃数据。

```typescript
// 修复代码
// Note: Only filter if messages are loaded; if not loaded yet, show all subagents
// (they will be validated again when messages load)
const currentMessages = currentThread?.messages;
let validSubagents = accumulatorSubagents;

if (currentMessages && currentMessages.length > 0) {
    const currentMessageIds = new Set(currentMessages.map(m => m.id));
    validSubagents = accumulatorSubagents.filter(s => {
        const isValid = currentMessageIds.has(s.parentMessageId);
        if (!isValid) {
            console.warn('[ChatLayout] Filtering out subagent with invalid parentMessageId:', s.taskId, s.parentMessageId);
        }
        return isValid;
    });
}
```

### 问题 6: 线程切换时状态未重置

**文件**: `src/pages/Chat.tsx`

**问题**：线程切换时`threadContentReady`和`hasScrolledRef`状态未重置，导致新线程内容立即显示而产生闪烁。

```typescript
// 修复代码
// Reset thread content visibility state when switching threads
// This ensures content is hidden during thread switch to prevent flicker
useEffect(() => {
    setThreadContentReady(false);
    hasScrolledRef.current = false;
}, [threadId]);
```

### 问题 7: 实时todo未在线程切换时清理

**文件**: `src/pages/Chat.tsx`

**问题**：线程切换时没有调用`clearRealtimeTodos()`，导致实时todo在不同线程间泄漏。

```typescript
// 修复代码
useEffect(() => {
    // ... other reset logic
    // Clear realtime todos to prevent cross-thread leakage
    clearRealtimeTodos();
}, [threadId, clearRealtimeTodos]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `59ab76f` | 线程切换时重置UI状态，防止内容闪烁 |
| `e30fbb5` | **主要修复**：使用AsyncLocalStorage实现线程隔离，替换全局状态 |
| `1e654bd` | 修复子代理消息过滤时机，避免数据未加载时过滤 |
| `9b9c73b` | 线程切换时清理实时todo状态 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据泄漏** | 严重 | 权限请求、todo项目跨线程显示 |
| **安全风险** | 严重 | 可能在错误上下文中处理工具权限 |
| **消息丢失** | 高 | 权限请求和子代理消息可能丢失 |
| **状态混乱** | 高 | 工具执行状态在线程间混乱 |
| **ID冲突** | 中 | 重复ID导致消息关联错误 |
| **UI闪烁** | 低 | 线程切换时视觉体验不佳 |

## 经验教训

### 1. 避免全局状态处理并发操作

在支持多线程/多上下文的应用中，**绝对不要使用全局变量**存储请求特定的状态。应当使用：
- `AsyncLocalStorage` (Node.js后端)
- React Context或状态管理 (前端)
- 显式的上下文参数传递

**行动项**: 审查所有全局状态，评估并发安全性，建立全局状态使用规范。

### 2. 全局存储，渲染时过滤

对于异步推送的数据（WebSocket、SSE等），应该采用"存储所有数据，渲染时过滤"的模式，避免在数据接收时过早丢弃：
- 存储来自所有上下文的数据
- 在UI层根据当前上下文过滤显示
- 确保上下文切换时数据不丢失

**行动项**: 建立WebSocket数据处理最佳实践文档。

### 3. 验证跨组件引用的时机

在显示关联数据时，需要考虑数据加载的时序性：
- 验证引用数据是否已完全加载
- 在数据未加载时跳过验证或使用默认行为
- 数据加载完成后重新验证

**行动项**: 添加数据关联验证的工具函数和检查清单。

### 4. 使用真正唯一的ID生成策略

避免使用全局计数器或时间戳+计数器的组合生成ID，这在并发场景下不够可靠：
- 使用`crypto.randomUUID()`或类似的UUID库
- 确保ID生成器无状态
- 在分布式环境中考虑机器ID前缀

**行动项**: 统一项目中的ID生成策略，建立代码检查规则。

## 预防措施

### 短期

- [ ] 添加多线程切换的集成测试用例
- [ ] 审查所有使用全局变量的模块
- [ ] 添加AsyncLocalStorage上下文的调试日志
- [ ] 实现WebSocket消息的线程ID验证告警

### 长期

- [ ] 设计完整的上下文管理架构，替换所有全局状态
- [ ] 实现线程状态的快照和恢复机制
- [ ] 添加E2E测试覆盖复杂的线程切换场景
- [ ] 建立并发安全编码规范和审查流程

## 相关文档

- `electron/anthropic-api.ts` - AI API ID生成修复
- `electron/google-anthropic-proxy.ts` - Google API代理ID生成修复
- `electron/responses-api.ts` - 响应API ID生成修复
- `electron/tools/permissionManager.ts` - 权限管理器上下文隔离
- `electron/tools/todoState.ts` - Todo状态管理重构
- `electron/tools/subagentContext.ts` - 子代理上下文管理
- `electron/tools/slashCommand.ts` - 斜杠命令上下文获取
- `electron/tools/todoWrite.ts` - Todo写入工具修复
- `src/components/ChatLayout.tsx` - 子代理消息过滤逻辑
- `src/pages/Chat.tsx` - 主聊天页面状态管理