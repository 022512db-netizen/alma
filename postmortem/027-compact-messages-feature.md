# Postmortem: 消息压缩功能问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-027 |
| **严重级别** | P1 - 高 (核心功能异常) |
| **影响范围** | 所有使用消息压缩功能的用户，包括自动压缩和手动 /compact 命令 |
| **发生时间** | 2026-01-10 ~ 2026-01-13 |
| **持续时间** | 约 72 小时 |
| **修复 Commits** | 18 个 |

## 事故描述

消息压缩功能存在多个严重问题，导致用户体验严重受损：

1. **自动压缩逻辑错误**：阈值设置不生效，压缩触发条件不准确
2. **上下文使用量显示错误**：压缩后仍显示压缩前的令牌数量，误导用户
3. **手动压缩功能缺陷**：/compact 命令触发条件过于严格，UI 反馈不佳
4. **状态管理混乱**：压缩状态在线程切换时未正确清理，导致跨线程污染
5. **压缩指示器显示异常**：压缩摘要读取位置错误，指示器在多轮对话中不显示
6. **错误处理不完善**：令牌限制错误无法自动恢复，用户收到的错误信息不明确

这些问题导致用户无法正确使用消息压缩功能，严重影响长对话的用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-10 23:25 | 实现令牌限制错误自动恢复机制 | `a402226` |
| 01-12 15:43 | 修复多轮对话中压缩指示器不显示 | `68fc20b` |
| 01-13 11:48 | 修复线程切换时压缩状态未清理 | `141472d` |
| 01-13 12:10 | 降低手动压缩的消息阈值 | `5cf78ce` |
| 01-13 12:13 | 改进手动压缩的 UI 反馈 | `ab81669` |
| 01-13 12:15 | 显示压缩完成结果 | `97b52d9` |
| 01-13 12:18 | 为手动压缩添加指示器消息 | `d4d88ae` |
| 01-13 12:24 | 添加压缩错误处理和调试日志 | `70ada12` |
| 01-13 12:31 | 改进错误消息显示和配置引用 | `45418f5` |
| 01-13 12:38 | 添加服务端压缩调试日志 | `ca6c7f6` |
| 01-13 12:39 | 添加 UI 压缩调试日志 | `b54666d` |
| 01-13 16:05 | **主要修复**：更新上下文使用量计算 | `9ed378c` |
| 01-13 16:11 | 修复手动压缩时滚动行为 | `951021d` |
| 01-13 16:13 | 优化滚动时机确保 UI 渲染 | `3472f41` |
| 01-13 16:21 | 修复压缩摘要读取位置 | `dfae87f` |
| 01-13 16:36 | 使用准确的原始令牌计数 | `0589e47` |
| 01-13 17:35 | 修复压缩后上下文使用量过滤 | `a243356` |
| 01-13 18:07 | **核心修复**：修复阈值设置在自动压缩中不生效 | `e5115f8` |

## 根因分析

### 问题 1: 自动压缩阈值设置不生效

**文件**: `electron/server.ts`

**问题**：自动压缩功能在有 API 使用数据时，使用绝对溢出检查 (isOverflow) 而不是用户配置的阈值，导致只有在接近 100% 时才触发压缩。

```typescript
// 问题代码
if (lastAssistantUsage && !lastAssistantIsSummary) {
    // Get model's output limit for proper overflow calculation
    const modelCapabilities = await getModelCapabilities(modelId, provider?.type ?? 'openai');
    const outputLimit = modelCapabilities.maxOutputTokens;

    // Use isOverflow: returns true if count > (context - output_reserve)
    shouldDoCompact = isOverflow(lastAssistantUsage, contextWindow, outputLimit, autoCompactSettings.enabled);
}
```

**修复**：使用用户配置的阈值进行判断，确保压缩在达到指定阈值时触发。

```typescript
// 修复代码
if (lastAssistantIsSummary) {
    console.log('[AutoCompact] Skipping pre-request check: last assistant message is already a compaction summary');
} else if (lastAssistantUsage) {
    // Use actual API token count with threshold check
    const threshold = autoCompactSettings.threshold || 80;
    const count = lastAssistantUsage.inputTokens + (lastAssistantUsage.cacheReadTokens ?? 0) + lastAssistantUsage.outputTokens;
    const usagePercent = (count / contextWindow) * 100;

    // Trigger compaction if usage exceeds threshold
    shouldDoCompact = usagePercent >= threshold;
}
```

### 问题 2: 压缩后上下文使用量显示错误

**文件**: `electron/server.ts`

**问题**：生成完成后的上下文使用量更新使用了所有消息（包括已压缩的），导致压缩后显示的使用量回到压缩前的数值。

```typescript
// 问题代码 - 缺少过滤逻辑
const contextTokens =
    totalUsage?.inputTokens != null
        ? totalUsage.inputTokens + (totalUsage.outputTokens ?? 0)
        : estimateTotalContextTokens(systemPrompt, freshMessages);
```

**修复**：过滤掉已压缩的消息，并将压缩指示器转换为摘要文本进行计算。

```typescript
// 修复代码
// Filter out compacted messages for accurate estimation
const effectiveMessages: UIMessage[] = [];
for (const dbMsg of dbMessages) {
    if (dbMsg.metadata?.isCompacted) continue;
    if (dbMsg.metadata?.isCompactionIndicator && dbMsg.metadata?.compactionSummary) {
        effectiveMessages.push({
            id: dbMsg.message.id,
            role: 'user',
            parts: [{ type: 'text', text: dbMsg.metadata.compactionSummary }],
        });
        continue;
    }
    if (dbMsg.metadata?.isCompactionIndicator) continue;
    effectiveMessages.push(dbMsg.message);
}
```

### 问题 3: 手动压缩触发条件过于严格

**文件**: `electron/context-compactor.ts`, `electron/server.ts`

**问题**：手动压缩需要至少 3 条消息，且要求消息数量超过 `keepRecentMessages + 2`，过于保守。

```typescript
// 问题代码
if (dbMessages.length < 3) {
    return res.status(400).json({
        success: false,
        error: 'Not enough messages to compact (minimum 3 required)',
    });
}

// If we have too few messages, don't compact
if (messages.length <= keepRecentMessages + 2) {
    return {
        summary: '',
        compactedMessages: messages,
        // ...
    };
}
```

**修复**：降低最低消息数量要求，并调整压缩判断条件。

```typescript
// 修复代码
if (dbMessages.length < 2) {
    return res.status(400).json({
        success: false,
        error: 'Not enough messages to compact (minimum 2 required)',
    });
}

// If we have too few messages to compact (need at least 1 message beyond keepRecentMessages), don't compact
if (messages.length <= keepRecentMessages) {
    return {
        summary: '',
        compactedMessages: messages,
        // ...
    };
}
```

### 问题 4: 压缩指示器 ID 处理错误

**文件**: `electron/server.ts`

**问题**：压缩指示器使用 `-summary` 后缀创建新 ID，导致后续压缩匹配失败。

```typescript
// 问题代码
messages.push({
    id: `${dbMsg.message.id}-summary`,
    role: 'user',
    parts: [
        {
            type: 'text',
            text: `<context_from_earlier_conversation>\n${dbMsg.metadata?.compactionSummary}\n</context_from_earlier_conversation>`,
        },
    ],
});
```

**修复**：保持原始消息 ID，确保后续压缩能正确匹配。

```typescript
// 修复代码
// IMPORTANT: Keep the original message ID so that subsequent compactions can correctly
// match and mark this message if it needs to be compacted again
messages.push({
    id: dbMsg.message.id,
    role: 'user',
    parts: [
        {
            type: 'text',
            text: `<context_from_earlier_conversation>\n${dbMsg.metadata?.compactionSummary}\n</context_from_earlier_conversation>`,
        },
    ],
});
```

### 问题 5: 压缩摘要读取位置错误

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：压缩摘要从下一条消息中读取，而不是从指示器消息的元数据中读取。

```typescript
// 问题代码
// Find the summary message (next message after this one with isCompactionSummary)
const currentIndex = currentThread.messages.findIndex(m => m.id === message.id);
let summaryContent = '';
if (currentIndex !== -1 && currentIndex + 1 < currentThread.messages.length) {
    const nextMessage = currentThread.messages[currentIndex + 1];
    if (nextMessage.metadata?.isCompactionSummary) {
        // Extract text from the summary message
        const textParts = (nextMessage.message.parts || []).filter(isTextPart);
        summaryContent = textParts
            .map(p => p.text)
            .join('\n')
            .replace(/<context_from_earlier_conversation>\n?/g, '')
            .replace(/\n?<\/context_from_earlier_conversation>/g, '')
            .trim();
    }
}
```

**修复**：直接从指示器消息的元数据中读取摘要。

```typescript
// 修复代码
// Get summary content from metadata (stored directly in the indicator message)
const summaryContent = message.metadata?.compactionSummary ?? '';
```

### 问题 6: 多轮对话中压缩指示器不显示

**文件**: `src/pages/Chat.tsx`

**问题**：TypingIndicator 只有在最后一条消息是用户消息时才显示，导致在多轮对话中压缩时看不到指示器。

```typescript
// 问题代码
{(localIsLoading || retryingMessageId) &&
    visibleMessages.length > 0 &&
    (retryingMessageId || visibleMessages[visibleMessages.length - 1].message.role === 'user') && (
        <div className="pb-4">
            <TypingIndicator
                // ...
                isCompacting={isCompacting}
                compactionInfo={compactionInfo}
            />
        </div>
    )}
```

**修复**：当正在压缩时，无论最后一条消息的角色如何都显示指示器。

```typescript
// 修复代码
{((localIsLoading || retryingMessageId) &&
    visibleMessages.length > 0 &&
    (retryingMessageId || visibleMessages[visibleMessages.length - 1].message.role === 'user')) ||
isCompacting ? (
    <div className="pb-4">
        <TypingIndicator
            // ...
            isCompacting={isCompacting}
            compactionInfo={compactionInfo}
        />
    </div>
) : null}
```

### 问题 7: 线程切换时压缩状态污染

**文件**: `src/pages/Chat.tsx`

**问题**：切换线程时没有清理压缩相关状态，导致压缩指示器在所有聊天窗口中持续显示。

```typescript
// 问题代码 - 缺少压缩状态清理
useEffect(() => {
    // ... 其他清理逻辑
}, [threadId, clearRealtimeTodos]);
```

**修复**：在线程切换时清理压缩状态。

```typescript
// 修复代码
useEffect(() => {
    // ... 其他清理逻辑
    // Clear context compaction state
    setIsCompacting(false);
    setCompactionInfo(null);
    // Clear realtime todos to prevent cross-thread leakage
    clearRealtimeTodos();
}, [threadId, clearRealtimeTodos]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a402226` | 实现令牌限制错误自动恢复和上下文使用量刷新 |
| `68fc20b` | 修复多轮对话中压缩指示器显示问题 |
| `141472d` | 修复线程切换时压缩状态未重置 |
| `5cf78ce` | 降低手动压缩的消息阈值要求 |
| `ab81669` | 改用 TypingIndicator 替代 toast 显示压缩进度 |
| `97b52d9` | 显示压缩完成后的结果信息 |
| `d4d88ae` | 为手动压缩添加压缩指示器消息 |
| `70ada12` | 添加压缩错误处理和调试日志 |
| `45418f5` | 显示实际错误消息并引用配置 |
| `ca6c7f6` | 添加服务端压缩指示器消息调试日志 |
| `b54666d` | 添加 UI 压缩消息调试日志 |
| `9ed378c` | **主要修复**：更新上下文使用量反映压缩结果 |
| `951021d` | 修复手动压缩开始时滚动到底部 |
| `3472f41` | 使用双重 rAF 确保 UI 渲染后滚动 |
| `dfae87f` | 修复从指示器元数据读取摘要 |
| `0589e47` | 使用最后 LLM 响应的准确原始令牌计数 |
| `a243356` | 修复生成后上下文使用量中的压缩消息过滤 |
| `e5115f8` | **核心修复**：自动压缩中遵循阈值设置 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 严重 | 自动压缩阈值设置不生效，压缩触发时机错误 |
| **显示错误** | 高 | 压缩后上下文使用量显示错误，误导用户 |
| **操作受限** | 高 | 手动压缩触发条件过严，用户无法主动压缩 |
| **用户困惑** | 中 | 手动压缩缺少适当的 UI 反馈和结果显示 |
| **状态污染** | 中 | 压缩状态在线程间泄漏，影响用户体验 |
| **错误处理** | 中 | 令牌限制错误无法自动恢复，错误信息不清晰 |

## 经验教训

### 1. 功能设计需要考虑用户配置的优先级

自动压缩功能在设计时，应该始终遵循用户配置的阈值设置，而不是在有 API 数据时忽略用户配置。**用户配置应该是最高优先级的决策依据**。

**行动项**: 建立配置优先级规范，确保用户设置始终被正确应用。

### 2. 状态管理需要完整的生命周期考虑

压缩功能涉及多个状态（isCompacting、compactionInfo），在设计状态管理时，必须考虑所有可能的状态变化场景，包括线程切换、错误发生等边缘情况。

**行动项**: 为每个功能建立完整的状态生命周期文档，明确状态的创建、更新和清理时机。

### 3. 数据过滤和计算需要保持一致性

在多个地方计算上下文使用量时，必须使用相同的过滤逻辑，确保显示的数据一致性。不同组件或函数中的重复逻辑应该抽象为共享函数。

**行动项**: 抽象上下文使用量计算为独立函数，确保所有调用点使用相同逻辑。

### 4. 用户体验需要完整的反馈循环

手动触发的功能（如 /compact 命令）需要提供完整的反馈：开始提示、进度显示、结果展示和错误处理。不能只依赖 toast 或单一的反馈方式。

**行动项**: 建立用户操作反馈标准，确保所有手动操作都有完整的反馈循环。

## 预防措施

### 短期

- [ ] 为压缩功能添加端到端测试，覆盖自动和手动压缩场景
- [ ] 审查所有状态管理，确保线程切换时正确清理
- [ ] 建立上下文使用量计算的单元测试
- [ ] 添加压缩配置的验证和测试

### 长期

- [ ] 重构压缩功能为独立模块，统一状态管理
- [ ] 建立配置优先级框架，确保用户设置始终生效
- [ ] 实现压缩功能的性能监控和错误上报
- [ ] 设计更完善的压缩策略，支持更灵活的压缩配置

## 相关文档

- `electron/server.ts` - 服务端压缩逻辑和 API 接口
- `electron/context-compactor.ts` - 核心压缩算法
- `src/pages/Chat.tsx` - 聊天页面压缩状态管理
- `src/components/ChatMessageCard.tsx` - 压缩指示器 UI 组件
- `src/components/TypingIndicator.tsx` - 压缩进度指示器
- `src/components/ui/popover.tsx` - 弹出框组件修复