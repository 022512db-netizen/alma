# Postmortem: 工具状态管理异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-035 |
| **严重级别** | P1 - 高 (用户体验严重受损) |
| **影响范围** | 所有使用工具执行功能的用户，包括 ToolSearch 动态激活和工具状态显示 |
| **发生时间** | 2026-01-13 20:07 ~ 2026-01-13 23:48 |
| **持续时间** | 约 3.7 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

工具状态管理系统出现多重故障，导致用户在使用 AI 工具时遇到严重的状态显示和功能执行问题：

1. **工具状态卡死**：用户停止生成后，工具仍显示"运行中"状态，无法正确反映已停止状态
2. **ToolSearch 功能失效**：动态工具发现和激活功能完全失效，影响工具的自动扩展能力
3. **UI 状态不同步**：前端无法正确检测和显示工具状态变化，用户体验混乱

这些问题导致工具执行流程的关键环节失效，严重影响了 AI 助手的工具使用体验和可靠性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-13 20:09 | 修复 ToolSearch 属性名错误 | `9d4f16d` |
| 01-13 23:27 | 修复工具停止状态管理 | `915305e` |
| 01-13 23:48 | 修复前端工具状态变化检测 | `122a03f` |

## 根因分析

### 问题 1: ToolSearch 动态激活失效

**文件**: `electron/server.ts`

**问题**：ToolSearch 工具结果使用了错误的属性名访问，导致动态工具激活功能完全失效。代码尝试从 `result.tools` 读取数据，但 AI SDK 的 ToolResult 类型实际使用 `output` 属性。

```typescript
// 问题代码
const toolResult = lastStep.toolResults.find((r: any) => r.toolCallId === toolCall.toolCallId);
if (toolResult?.result?.tools && Array.isArray(toolResult.result.tools)) {
    // Extract discovered tool IDs
    for (const discoveredTool of toolResult.result.tools) {
        if (discoveredTool.id && selectedTools[discoveredTool.id]) {
            dynamicallyActivatedTools.add(discoveredTool.id);
        }
    }
}
```

**修复**：使用正确的 `output` 属性访问工具结果，并改进类型安全性。

```typescript
// 修复代码
const toolResult = lastStep.toolResults.find(r => r.toolCallId === toolCall.toolCallId);
if (toolResult?.output?.tools && Array.isArray(toolResult.output.tools)) {
    // Extract discovered tool IDs
    for (const discoveredTool of toolResult.output.tools) {
        if (discoveredTool.id && selectedTools[discoveredTool.id]) {
            dynamicallyActivatedTools.add(discoveredTool.id);
        }
    }
}
```

### 问题 2: 生成停止时工具状态未正确更新

**文件**: `electron/server.ts`

**问题**：当用户停止 AI 生成时，系统只更新推理（reasoning）部分的状态为完成，但忽略了正在运行的工具部分。导致工具永远显示为"运行中"状态。

```typescript
// 问题代码
const updatedParts = lastMessage.message.parts.map(part => {
    if (part.type === 'reasoning' && (part as any).state === 'streaming') {
        updated = true;
        return { ...part, state: 'done' as const };
    }
    return part;
});
```

**修复**：在停止生成时，同时将处于 `input-streaming` 或 `input-available` 状态的工具标记为 `output-error`。

```typescript
// 修复代码
const updatedParts = lastMessage.message.parts.map(part => {
    // Mark streaming reasoning as done
    if (part.type === 'reasoning' && (part as any).state === 'streaming') {
        updated = true;
        return { ...part, state: 'done' as const };
    }
    // Mark running tool parts as stopped (output-error with errorText)
    // This handles both regular tools (tool-*) and dynamic tools
    if (
        (part.type?.startsWith('tool-') || part.type === 'dynamic-tool') &&
        ((part as any).state === 'input-streaming' || (part as any).state === 'input-available')
    ) {
        updated = true;
        return {
            ...part,
            state: 'output-error' as const,
            errorText: 'Generation stopped',
        };
    }
    return part;
});
```

### 问题 3: 前端工具状态变化检测缺失

**文件**: `src/components/ChatLayout.tsx`

**问题**：前端在处理 `message_updated` 事件时，无法正确检测工具状态的变化（如从 `input-available` 到 `output-error`），导致 UI 不更新。

```typescript
// 问题代码
if (message.type === 'message_updated' && deltaAccumulator.hasMessage(messageData.id)) {
    const accumulatedMessage = deltaAccumulator.getMessage(messageData.id);
    const hasImportantMetadata = messageData.metadata?.usedMemories?.length || /* ... */;
    const hasNewParts = updatedPartsCount > currentPartsCount;
    // Skip update only if no important changes (no metadata updates AND no new parts)
    if (!hasImportantMetadata && !hasNewParts) {
        return;
    }
}
```

**修复**：在同步累加器之前获取消息状态，并添加工具状态变化检测逻辑。

```typescript
// 修复代码
// Get accumulated message BEFORE syncing (needed for state comparison)
const shouldGetAccumulated = message.type === 'message_updated' && deltaAccumulator.hasMessage(messageData.id);
const accumulatedMessageBeforeSync = shouldGetAccumulated ? deltaAccumulator.getMessage(messageData.id) : null;

// Always sync the accumulator (keeps state current when user switches away and back)
deltaAccumulator.syncMessage(messageData);

if (message.type === 'message_updated' && accumulatedMessageBeforeSync) {
    // Check if any tool part state changed (e.g., from running to stopped/error)
    const hasToolStateChange = messageData.message.parts?.some((part, idx) => {
        if (!part.type?.startsWith('tool-') && part.type !== 'dynamic-tool') return false;
        const currentPart = accumulatedMessageBeforeSync?.message.parts?.[idx];
        return currentPart && (currentPart as { state?: string }).state !== (part as { state?: string }).state;
    });
    // Skip update only if no important changes (no metadata updates AND no new parts AND no tool state change)
    if (!hasImportantMetadata && !hasNewParts && !hasToolStateChange) {
        return;
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9d4f16d` | 修复 ToolSearch 结果属性名错误，恢复动态工具激活功能 |
| `915305e` | 修复生成停止时工具状态管理，防止工具永远显示运行中 |
| `122a03f` | 修复前端工具状态变化检测，确保 UI 正确更新工具状态 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 严重 | ToolSearch 无法动态激活发现的工具 |
| **状态混乱** | 高 | 停止生成后工具仍显示"运行中"状态 |
| **UI 不同步** | 高 | 前端无法反映工具状态的实际变化 |
| **用户困惑** | 中 | 用户无法判断工具的真实执行状态 |

## 经验教训

### 1. 严格遵循 API 契约和类型定义

属性名错误是一个典型的 API 契约违反问题。AI SDK 明确定义了 `StepResult<ToolSet>` 类型中工具结果使用 `output` 属性，但代码错误地使用了 `result` 属性。

**行动项**: 启用 TypeScript 严格模式，移除所有 `any` 类型标注，确保编译时类型检查。

### 2. 状态管理需要考虑所有生命周期事件

工具状态管理只考虑了正常完成流程，忽略了用户主动停止的异常流程。这类不完整的状态机设计是状态管理 bug 的常见原因。

**行动项**: 为所有工具状态建立完整的状态机图，包括异常终止路径。

### 3. 前后端状态同步需要完整的变化检测

前端的增量更新逻辑遗漏了工具状态变化这一重要场景。状态同步系统必须检测所有可能的状态变化类型。

**行动项**: 建立状态变化检测的测试用例，覆盖所有可能的状态转换。

## 预防措施

### 短期

- [ ] 为 ToolSearch 功能添加端到端测试
- [ ] 添加工具状态生命周期的集成测试
- [ ] 实施 TypeScript 严格模式检查
- [ ] 添加工具状态变化的日志监控

### 长期

- [ ] 重构工具状态管理为完整的状态机模式
- [ ] 实现统一的前后端状态同步框架
- [ ] 建立工具系统的完整测试覆盖
- [ ] 添加工具执行状态的可视化调试工具

## 相关文档

- `electron/server.ts` - 后端工具状态管理和 ToolSearch 逻辑
- `src/components/ChatLayout.tsx` - 前端消息状态同步和 UI 更新逻辑
- AI SDK StepResult 类型定义 - 工具结果数据结构规范