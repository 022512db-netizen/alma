# Postmortem: 线程切换数据泄漏

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-003 |
| **严重级别** | P0 - 严重 (数据安全问题) |
| **影响范围** | 所有在 AI 生成期间切换线程的用户 |
| **发生时间** | 2026-01-09 ~ 2026-01-11 |
| **持续时间** | 约 42 小时 |
| **修复 Commits** | 4 个 |

## 事故描述

当用户在 AI 正在生成响应时切换到另一个聊天线程，会发生多种数据泄漏和状态污染问题：

1. **消息跨线程显示**：一个线程的消息出现在另一个线程中
2. **权限请求丢失/错位**：工具权限请求显示在错误的线程或完全丢失
3. **子代理消息错位**：Task 工具的子代理消息显示在错误的父消息下
4. **Todo 项目泄漏**：一个对话的 todo 项目出现在另一个对话中
5. **UI 闪烁**：切换线程时出现视觉闪烁和残留内容

这是一个涉及**数据安全**的严重问题，用户可能会在错误的上下文中批准权限请求。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-09 22:12 | 修复队列消息丢失 | `0194528` |
| 01-10 14:51 | 修复 UI 闪烁 | `c747641` |
| 01-10 16:22 | **主要修复**：跨线程数据隔离 | `c060c71` |
| 01-11 16:16 | 修复实时 todo 泄漏 | `c58d755` |

## 根因分析

### 核心问题：全局状态在多线程环境中的使用

系统中多个模块使用全局变量来存储当前执行上下文，这在用户切换线程时会被覆盖：

```typescript
// 问题代码模式 - 多处存在
let idCounter = 0;  // 全局 ID 计数器
let currentContext = null;  // 全局执行上下文
let currentThreadId = null;  // 全局线程 ID
```

### 具体问题分解

#### 1. React Key 导致组件过早卸载

**文件**: `src/components/ChatLayout.tsx`

```typescript
// 问题代码
<div className="h-full" key={threadId}>

// 修复代码
<div className="h-full">
```

React 的 `key` 属性变化会导致组件完全卸载并重新挂载，销毁所有本地状态。这导致：
- 队列中的消息在状态保存前丢失
- 线程切换效果无法正确执行

#### 2. 全局 ID 计数器碰撞

**文件**: `anthropic-api.ts`, `google-anthropic-proxy.ts`, `responses-api.ts`

```typescript
// 问题代码
let idCounter = 0;
function generateUniqueId(prefix: string): string {
    idCounter++;
    return `${prefix}_${Date.now().toString(36)}_${idCounter.toString(36)}`;
}

// 修复代码
function generateUniqueId(prefix: string): string {
    return `${prefix}_${randomUUID()}`;
}
```

#### 3. 权限管理器使用全局上下文

**文件**: `permissionManager.ts`

```typescript
// 问题代码
private currentContext: ToolExecutionContext | null = null;

// 修复代码 - 使用 AsyncLocalStorage
const context = toolHooksContext.getContext();
```

#### 4. WebSocket 处理器过早过滤

**文件**: `Chat.tsx`

```typescript
// 问题代码 - 过早过滤导致数据丢失
ws.on('permission_request', (data) => {
    if (data.threadId !== currentThreadId) return;  // 其他线程的请求被丢弃
    setPermissionRequests(prev => [...prev, data]);
});

// 修复代码 - 存储所有数据，渲染时过滤
const [allPermissionRequests, setAllPermissionRequests] = useState(new Map());
// 渲染时过滤
const currentThreadRequests = useMemo(() =>
    [...allPermissionRequests.values()].filter(r => r.threadId === threadId),
    [allPermissionRequests, threadId]
);
```

#### 5. 子代理消息缺少验证

**文件**: `ChatLayout.tsx`

```typescript
// 修复代码 - 验证 parentMessageId 存在于当前线程
const currentMessageIds = new Set(currentThread?.messages.map(m => m.id) ?? []);
const validSubagents = accumulatorSubagents.filter(s => {
    const isValid = currentMessageIds.has(s.parentMessageId);
    if (!isValid) {
        console.warn('[ChatLayout] Filtering out subagent with invalid parentMessageId');
    }
    return isValid;
});
```

## 复现步骤

1. 打开应用，创建两个聊天线程 A 和 B
2. 在线程 A 中发送一个需要使用工具的复杂请求
3. 在 AI 正在生成/等待权限时，快速切换到线程 B
4. 观察：
   - 线程 A 的消息可能出现在线程 B 中
   - 权限请求可能显示在线程 B 中
   - Todo 项目可能跨线程显示

## 修复方案

### 1. 使用 AsyncLocalStorage 进行线程隔离

Node.js 的 `AsyncLocalStorage` 在异步操作之间保持上下文，是处理并发请求隔离的正确模式：

```typescript
import { AsyncLocalStorage } from 'async_hooks';

interface ToolExecutionContext {
    threadId: string;
    messageId: string;
}

const toolHooksContext = new AsyncLocalStorage<ToolExecutionContext>();

// 在请求处理开始时设置上下文
toolHooksContext.run({ threadId, messageId }, async () => {
    // 所有嵌套的异步操作都能访问正确的上下文
    await executeTools();
});

// 在任何地方获取上下文
function getCurrentThreadId(): string {
    return toolHooksContext.getStore()?.threadId;
}
```

### 2. 全局存储，本地过滤

对于 WebSocket 推送的数据，应该存储所有数据，在渲染时根据当前线程过滤：

```typescript
// 存储所有线程的请求
const [allRequests, setAllRequests] = useState<Map<string, Request>>(new Map());

// 渲染时过滤当前线程
const currentRequests = useMemo(() =>
    [...allRequests.values()].filter(r => r.threadId === threadId),
    [allRequests, threadId]
);
```

### 3. 验证跨组件引用

显示关联数据时，验证引用的有效性：

```typescript
// 验证子代理的 parentMessageId 存在
const validSubagents = subagents.filter(s =>
    currentMessageIds.has(s.parentMessageId)
);
```

### 4. 使用 UUID 替代计数器

```typescript
import { randomUUID } from 'crypto';

function generateUniqueId(prefix: string): string {
    return `${prefix}_${randomUUID()}`;
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始架构设计 | 使用全局状态存储请求上下文 |
| React key 使用 | 用 key 强制重新挂载组件 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `0194528` | 移除 `key={threadId}` 保留组件状态 |
| `c747641` | 添加线程切换时的状态重置 |
| `c060c71` | **主要修复**：AsyncLocalStorage、UUID、验证 |
| `c58d755` | 清理实时 todo 状态 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据泄漏** | 严重 | 消息显示在错误的线程 |
| **安全风险** | 严重 | 权限请求可能在错误上下文被批准 |
| **数据丢失** | 高 | 权限请求可能丢失 |
| **用户困惑** | 中 | Todo 项目跨线程显示 |
| **视觉问题** | 低 | UI 闪烁 |

## 经验教训

### 1. 避免全局状态处理并发请求

在处理可能并发的用户操作时，**永远不要使用全局变量**存储请求特定的上下文。使用：
- `AsyncLocalStorage` (Node.js)
- React Context (前端)
- 请求参数传递

**行动项**: 审查所有全局状态，评估并发安全性。

### 2. 全局存储，本地过滤

对于异步推送的数据（WebSocket、SSE），采用"存储所有，渲染时过滤"的模式，避免在接收时丢弃数据。

**行动项**: 建立 WebSocket 数据处理规范。

### 3. 验证跨组件引用

显示关联数据时，始终验证引用的有效性，防止显示过期或错误的数据。

**行动项**: 添加关联数据验证的工具函数。

### 4. React key 的正确使用

`key` 属性用于帮助 React 识别列表项，不应该用于强制组件重新挂载。需要重置状态时，使用 `useEffect` 显式重置。

**行动项**: 添加 ESLint 规则检测 key 的误用。

## 预防措施

### 短期

- [ ] 添加跨线程操作的集成测试
- [ ] 审查所有全局状态的并发安全性
- [ ] 添加 WebSocket 消息的 threadId 验证日志

### 长期

- [ ] 重构为完全基于 AsyncLocalStorage 的上下文管理
- [ ] 实现线程切换的状态快照和恢复机制
- [ ] 添加 E2E 测试覆盖线程切换场景

## 架构建议

### 推荐的上下文传递模式

```
请求入口
    │
    ├─ AsyncLocalStorage.run(context)
    │       │
    │       ├─ 工具执行
    │       │       │
    │       │       └─ getStore() 获取上下文
    │       │
    │       └─ 权限检查
    │               │
    │               └─ getStore() 获取上下文
    │
    └─ 响应
```

## 相关文档

- `electron/server.ts` - 主要后端修改
- `src/pages/Chat.tsx` - 主要前端修改
- `src/components/ChatLayout.tsx` - 组件状态管理
- `electron/tools/permissionManager.ts` - 权限管理
- `electron/tools/todoState.ts` - Todo 状态管理
