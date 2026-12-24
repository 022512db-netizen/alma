# Postmortem: 工具调用检测和处理故障

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-052 |
| **严重级别** | P1 - 高 (功能完全失效) |
| **影响范围** | 所有使用 Telegram 接口进行工具调用的用户 |
| **发生时间** | 2026-02-10 04:20:57 ~ 2026-02-10 14:41:56 |
| **持续时间** | 约 10 小时 20 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

当用户通过 Telegram 接口与 AI 助手交互，AI 需要调用工具（如 UpdateSettings、文件操作等）时，出现了严重的消息传递故障：

1. **工具调用检测失败**：系统无法正确识别工具调用，导致工具执行状态未被跟踪
2. **消息重复或丢失**：AI 工具调用后的响应可能被重复发送或完全丢失
3. **生成流程中断**：工具调用完成后，最终响应未能正确传递给用户
4. **状态追踪错误**：活跃生成会话的状态管理出现竞态条件，导致会话丢失

这个问题严重影响了用户体验，特别是对于需要使用工具完成复杂任务的场景，用户可能会看到不完整或错误的响应。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-10 04:20 | **首次修复**：处理工具调用连续性 | `005859b` |
| 02-10 04:50 | 添加丢失生成追踪器的恢复机制 | `d2d653e` |
| 02-10 05:09 | 修复多轮工具调用处理 | `37f256f` |
| 02-10 13:54 | 改进工具调用检测和恢复机制 | `f92a5ef` |
| 02-10 14:41 | **根本原因修复**：工具类型检测错误 | `7720247` |

## 根因分析

### 问题 1: 工具类型检测逻辑错误

**文件**: `electron/channels/message-bridge.ts`

**问题**：系统使用硬编码的 `'tool-invocation'` 类型来检测工具调用，但实际工具部件使用的是 `'tool-{name}'` 格式（如 `tool-UpdateSettings`），导致工具调用完全未被检测到。

```typescript
// 问题代码
} else if (delta.type === 'part_add' && delta.part?.type === 'tool-invocation') {
    const toolName = delta.part.toolInvocation?.toolName || delta.part.toolName || 'unknown';
    gen.toolStatus.push(`🔧 Using: ${toolName}`);
```

**修复**：添加 `startsWith('tool-')` 检测逻辑，同时保留向后兼容。

```typescript
// 修复代码
} else if (delta.type === 'part_add' && (delta.part?.type === 'tool-invocation' || delta.part?.type?.startsWith?.('tool-'))) {
    const toolName = delta.part.toolInvocation?.toolName || delta.part.toolName || 'unknown';
    gen.toolStatus.push(`🔧 Using: ${toolName}`);
    debugLog('[MessageBridge] Tool detected via delta:', toolName, 'partType:', delta.part?.type);
```

### 问题 2: 工具调用完成判断逻辑缺陷

**文件**: `electron/channels/message-bridge.ts`

**问题**：当 AI 使用工具时，`generation_completed` 事件会触发两次：工具调用后一次，最终响应后一次。系统错误地在第一次完成时就发送消息并清理状态，导致最终响应丢失。

```typescript
// 问题代码 - 没有工具调用检测
private async handleGenerationCompleted(data: { threadId: string }): Promise<void> {
    const gen = this.activeGenerations.get(data.threadId);
    if (!gen) return;
    // 直接发送消息，没有考虑工具调用状态
}
```

**修复**：检测工具调用状态，跳过中间完成事件，只在最终完成时发送消息。

```typescript
// 修复代码
// If there were tool calls in this round, don't finalize yet.
// Reset and wait for the next generation_completed (after tool execution).
if (gen.toolStatus.length > 0) {
    debugLog('[MessageBridge] Tool calls detected, waiting for next completion. Tools:', gen.toolStatus.length);
    gen.accumulatedText = ''; // Reset — the final text will come in next round
    gen.toolStatus = []; // Reset tool tracking for next round
    return;
}
```

### 问题 3: 数据库回退检测不完整

**文件**: `electron/channels/message-bridge.ts`

**问题**：当 delta 事件丢失工具调用信息时，数据库回退检测同样使用错误的类型判断，无法正确识别工具调用。

```typescript
// 问题代码
if (lastPart?.type === 'tool-invocation') {
    debugLog('[MessageBridge] Tool calls detected via DB check, waiting for next completion');
```

**修复**：数据库检测也使用 `startsWith('tool-')` 逻辑。

```typescript
// 修复代码
if (lastPart?.type === 'tool-invocation' || (lastPart?.type as string)?.startsWith?.('tool-')) {
    debugLog('[MessageBridge] Tool calls detected via DB check, waiting for next completion');
```

### 问题 4: 错误的 SQLite 查询方法

**文件**: `electron/channels/message-bridge.ts`

**问题**：恢复机制使用了不存在的 `getActiveMapping` 方法，导致恢复失败。

```typescript
// 问题代码
const mapping = channelMappingService.getActiveMapping('telegram');
if (!mapping || mapping.threadId !== data.threadId) return;
const chatId = parseInt(mapping.chatId);
```

**修复**：直接使用 SQLite 查询获取映射关系。

```typescript
// 修复代码
const sqlite = databaseService.getSqlite();
if (!sqlite) return;
const mappingRow = sqlite
    .prepare('SELECT external_chat_id FROM channel_mappings WHERE platform = ? AND thread_id = ? AND is_active = 1 LIMIT 1')
    .get('telegram', data.threadId) as { external_chat_id: string } | undefined;
if (!mappingRow) return;
const chatId = parseInt(mappingRow.external_chat_id);
```

### 问题 5: 竞态条件导致的状态丢失

**文件**: `electron/channels/message-bridge.ts`

**问题**：在工具调用过程中，活跃生成状态可能因为竞态条件而丢失，导致最终响应无法发送。

```typescript
// 问题代码 - 没有恢复机制
private async handleGenerationCompleted(data: { threadId: string }): Promise<void> {
    const gen = this.activeGenerations.get(data.threadId);
    if (!gen) return; // 直接返回，响应丢失
}
```

**修复**：添加从数据库恢复最新消息的机制。

```typescript
// 修复代码
if (!gen) {
    // Fallback: gen was lost (race condition with tool continuations).
    // Try to recover by reading the latest assistant message from DB and sending it.
    try {
        const thread = databaseService.getThreadById(data.threadId);
        if (!thread) return;
        // 从数据库读取最新助手消息并发送
        const lastAssistant = [...messages].reverse().find((m: any) => {
            const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
            return msg.role === 'assistant';
        });
        // 恢复并发送消息
    } catch (err) {
        debugLog('[MessageBridge] Fallback recovery error:', err instanceof Error ? err.stack || err.message : JSON.stringify(err));
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `005859b` | 检测工具调用并延迟第一次完成事件处理 |
| `d2d653e` | 添加丢失生成追踪器的数据库恢复机制 |
| `37f256f` | 移除单次工具调用限制，支持多轮工具调用 |
| `f92a5ef` | 添加数据库回退检测和 SQLite 查询修复 |
| `7720247` | **关键修复**：纠正工具类型检测逻辑和错误通知 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | 工具调用后的 AI 响应无法传递给用户 |
| **消息丢失** | 严重 | 用户无法看到工具执行后的完整结果 |
| **重复响应** | 中 | 可能收到不完整的中间响应 |
| **无错误提示** | 中 | 系统错误时用户无法得到明确反馈 |
| **工作流中断** | 高 | 依赖工具调用的任务无法正常完成 |

## 经验教训

### 1. 避免硬编码类型检测

在处理动态类型系统时，不应该依赖硬编码的精确匹配。工具类型使用 `tool-{name}` 格式，而不是固定的 `tool-invocation`，说明系统设计中存在类型定义不一致的问题。

**行动项**: 建立统一的类型定义文档，并在代码中使用模式匹配替代精确匹配。

### 2. 异步事件序列需要状态机管理

AI 工具调用涉及复杂的异步事件序列：`message_delta` → `generation_completed` → 工具执行 → `generation_completed`。简单的标志位无法正确处理多轮工具调用。

**行动项**: 设计正式的状态机来管理生成流程的各个阶段。

### 3. 实现多层次的容错机制

单一的检测机制（delta 事件）可能失效，需要多重保障：delta 检测、数据库回退检测、状态恢复机制。

**行动项**: 对关键业务流程实施多层次容错设计，确保在任何单点失效时都有备用方案。

### 4. 竞态条件需要显式处理

在高并发的异步环境中，状态丢失是常见问题。需要在设计阶段就考虑竞态条件的处理。

**行动项**: 为所有状态管理模块添加竞态条件检测和恢复机制。

## 预防措施

### 短期

- [ ] 添加工具调用流程的端到端集成测试
- [ ] 实施工具类型检测的单元测试覆盖
- [ ] 添加生成状态丢失的监控和告警
- [ ] 建立工具调用错误的用户通知机制

### 长期

- [ ] 重构为基于状态机的生成流程管理
- [ ] 实现工具调用类型的统一类型系统
- [ ] 设计更健壮的异步事件处理架构
- [ ] 建立消息传递的端到端追踪系统

## 架构建议

### 推荐的工具调用处理模式

```
用户请求
    │
    ├─ 开始生成 (状态: GENERATING)
    │       │
    │       ├─ Delta 事件监听
    │       │       │
    │       │       └─ 工具调用检测 → 状态: TOOL_PENDING
    │       │
    │       └─ 第一次完成事件 → 跳过 (状态仍为 TOOL_PENDING)
    │
    ├─ 工具执行 (后台)
    │
    └─ 第二次完成事件 → 发送最终响应 (状态: COMPLETED)
```

### 状态管理优化

```typescript
enum GenerationState {
    GENERATING = 'generating',
    TOOL_PENDING = 'tool_pending', 
    COMPLETED = 'completed',
    ERROR = 'error'
}

interface GenerationTracker {
    state: GenerationState;
    toolCalls: string[];
    completionCount: number;
    // ... other fields
}
```

## 相关文档

- `electron/channels/message-bridge.ts` - 主要修复文件，消息桥接和工具调用处理
- `electron/services/database.ts` - 数据库查询和消息恢复
- `electron/services/channel-mapping.ts` - Telegram 频道映射服务