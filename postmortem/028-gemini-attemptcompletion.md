# Postmortem: Gemini模型AttemptCompletion问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-028 |
| **严重级别** | P2 - 中等 (功能缺陷，影响用户体验) |
| **影响范围** | 使用 Gemini 模型的用户无法看到 AttemptCompletion 工具的输出结果 |
| **发生时间** | 2026-01-11 ~ 2026-01-12 |
| **持续时间** | 约 25 小时 |
| **修复 Commits** | 10 个 |

## 事故描述

Gemini 模型的 AttemptCompletion 工具存在多个严重问题，导致该功能完全无法正常工作：

1. **工具注入失败**：AttemptCompletion 工具未能正确注入到 Gemini 模型的工具列表中，导致模型无法使用该工具
2. **重试逻辑缺陷**：即使没有调用任何工具，系统也会错误地触发重试机制，造成无限循环
3. **工具激活失败**：即使工具被添加到 selectedTools，也没有被添加到 initialActiveTools，导致实际上无法传递给 LLM
4. **UI 渲染问题**：前端缺少 AttemptCompletion 的专用组件，无法正确显示工具输出结果
5. **模型识别错误**：大小写敏感的字符串匹配导致部分 Gemini 模型无法被正确识别

这些问题导致 Gemini 模型无法完成任务并向用户提供完成状态反馈，严重影响了工作流的完整性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-11 23:50 | **初始实现**：添加 AttemptCompletion UI 组件 | `9429be6` |
| 01-11 23:59 | 修复重试逻辑：仅在调用工具时触发重试 | `f113dfa` |
| 01-12 00:12 | 修复跨重试迭代的工具调用跟踪 | `c8ce87e` |
| 01-12 00:47 | **核心修复**：使用 modelId 检查注入工具 | `9315388` |
| 01-12 00:47 | 修复工具头部对齐和文本截断 | `5284719` |
| 01-12 00:48 | 移除大小写转换的模型检查 | `19ea913` |
| 01-12 00:49 | 回滚大小写处理更改 | `24d8cf7` |
| 01-12 00:57 | **关键修复**：添加到 initialActiveTools | `c7704c3` |
| 01-12 00:58 | 使用 Response 组件渲染 Markdown | `faff2da` |
| 01-12 01:05 | 移除图标，仅渲染内容 | `4dafb3e` |

## 根因分析

### 问题 1: 工具注入条件错误

**文件**: `electron/server.ts`

**问题**：AttemptCompletion 工具的注入逻辑使用了错误的条件判断，基于 provider 类型而非实际的 modelId。这导致很多 Gemini 模型无法获得 AttemptCompletion 工具。

```typescript
// 问题代码
if ((providerType === 'google' || pluginSdkType === 'google') && selectedTools && !('AttemptCompletion' in selectedTools)) {
    const modelSupportsImageOutputForAttempt = await supportsImageOutput(modelId, providerType === 'google' ? 'google' : 'plugin');
    if (!modelSupportsImageOutputForAttempt) {
        selectedTools['AttemptCompletion'] = builtInTools.AttemptCompletion;
        console.log(`[AttemptCompletion] Auto-injected AttemptCompletion tool for Gemini model in API: ${modelId}`);
    }
}
```

**修复**：改为基于 modelId 检查，并处理 null selectedTools 的情况。

```typescript
// 修复代码
const isGeminiModelForApi = modelId.toLowerCase().includes('gemini');
if (isGeminiModelForApi) {
    const modelSupportsImageOutputForAttempt = await supportsImageOutput(modelId, providerType === 'google' ? 'google' : 'plugin');
    if (!modelSupportsImageOutputForAttempt) {
        if (!selectedTools) {
            selectedTools = {};
        }
        if (!('AttemptCompletion' in selectedTools)) {
            selectedTools['AttemptCompletion'] = builtInTools.AttemptCompletion;
            console.log(`[AttemptCompletion] Auto-injected AttemptCompletion tool for Gemini model in API: ${modelId}`);
        }
    }
}
```

### 问题 2: 工具未添加到 initialActiveTools

**文件**: `electron/server.ts`

**问题**：即使 AttemptCompletion 被添加到 selectedTools 池中，也没有被添加到 initialActiveTools 数组，导致工具实际上不会传递给 LLM。

```typescript
// 问题代码 - 缺少 initialActiveTools 处理
selectedTools['AttemptCompletion'] = builtInTools.AttemptCompletion;
console.log(`[AttemptCompletion] Auto-injected AttemptCompletion tool for Gemini model: ${modelId}`);
```

**修复**：同时将工具添加到 initialActiveTools 数组中。

```typescript
// 修复代码
selectedTools['AttemptCompletion'] = builtInTools.AttemptCompletion;
console.log(`[AttemptCompletion] Auto-injected AttemptCompletion tool for Gemini model: ${modelId}`);
// Also add to initialActiveTools so it's actually available to the model
if (initialActiveTools && !initialActiveTools.includes('AttemptCompletion')) {
    initialActiveTools.push('AttemptCompletion');
    console.log(`[AttemptCompletion] Added AttemptCompletion to initialActiveTools`);
}
```

### 问题 3: 错误的重试触发条件

**文件**: `electron/server.ts`

**问题**：重试逻辑在任何情况下都会触发，只要没有调用 AttemptCompletion，即使没有调用任何其他工具。这会导致不必要的重试循环。

```typescript
// 问题代码
if (!calledAttemptCompletion && attemptCompletionReminderCount < MAX_ATTEMPT_COMPLETION_REMINDERS) {
    attemptCompletionReminderCount++;
    // 触发重试...
}
```

**修复**：只有在调用了其他工具但没有调用 AttemptCompletion 时才触发重试。

```typescript
// 修复代码
const calledOtherTools = steps.some((step: any) => step.toolCalls?.some((tc: any) => tc.toolName !== 'AttemptCompletion'));
const calledAttemptCompletion = steps.some((step: any) =>
    step.toolCalls?.some((tc: any) => tc.toolName === 'AttemptCompletion')
);

if (calledOtherTools && !calledAttemptCompletion && attemptCompletionReminderCount < MAX_ATTEMPT_COMPLETION_REMINDERS) {
    attemptCompletionReminderCount++;
    // 触发重试...
}
```

### 问题 4: 跨重试迭代的状态追踪缺失

**文件**: `electron/server.ts`

**问题**：重试逻辑只检查当前迭代的工具调用，而不考虑之前迭代中的工具调用，导致误判。

```typescript
// 问题代码 - 只检查当前 steps
const calledOtherTools = steps.some((step: any) => step.toolCalls?.some((tc: any) => tc.toolName !== 'AttemptCompletion'));
```

**修复**：添加会话级别的工具调用追踪变量。

```typescript
// 修复代码
// Track if any tools (excluding AttemptCompletion) were called across all retry iterations
let hasCalledOtherToolsInSession = false;

// Update session-level tracking if other tools were called in current steps
const calledOtherToolsInCurrentSteps = steps.some((step: any) =>
    step.toolCalls?.some((tc: any) => tc.toolName !== 'AttemptCompletion')
);
if (calledOtherToolsInCurrentSteps) {
    hasCalledOtherToolsInSession = true;
}

if (hasCalledOtherToolsInSession && !calledAttemptCompletion && attemptCompletionReminderCount < MAX_ATTEMPT_COMPLETION_REMINDERS) {
    // 触发重试...
}
```

### 问题 5: 前端缺少 AttemptCompletion 组件

**文件**: `src/components/ChatMessageCard.tsx`, `src/components/ai-elements/attempt-completion-block.tsx`

**问题**：前端没有专门的组件来渲染 AttemptCompletion 工具的输出，导致用户看不到完成状态。

```typescript
// 问题代码 - 缺少 AttemptCompletion 处理
// 只有通用的 ToolCallBlock，没有专门的处理逻辑
```

**修复**：创建专门的 AttemptCompletionBlock 组件并在 ChatMessageCard 中集成。

```typescript
// 修复代码
// Check if this is an AttemptCompletion tool
if (rawToolName === 'AttemptCompletion') {
    return (
        <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
            <AttemptCompletionBlock part={part} />
        </div>
    );
}
```

### 问题 6: UI 组件渲染问题

**文件**: `src/components/ai-elements/attempt-completion-block.tsx`

**问题**：AttemptCompletion 组件使用纯文本渲染，无法正确显示 Markdown 内容，且包含不必要的图标。

```typescript
// 问题代码
<p className="text-base leading-relaxed text-foreground whitespace-pre-wrap break-words">{result}</p>
```

**修复**：使用 Response 组件支持 Markdown 渲染，并简化 UI。

```typescript
// 修复代码
return <Response isStreaming={isStreaming}>{result}</Response>;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9429be6` | **初始实现**：添加 AttemptCompletion UI 组件和基础功能 |
| `f113dfa` | 修复重试逻辑：仅在调用工具时触发重试 |
| `c8ce87e` | 修复跨重试迭代的工具调用跟踪 |
| `9315388` | **核心修复**：使用 modelId 检查注入工具，处理 null selectedTools |
| `5284719` | 修复工具头部对齐和文本截断 |
| `19ea913` | 尝试移除大小写转换（后被回滚） |
| `24d8cf7` | 回滚大小写处理更改 |
| `c7704c3` | **关键修复**：添加 AttemptCompletion 到 initialActiveTools |
| `faff2da` | 使用 Response 组件支持 Markdown 渲染 |
| `4dafb3e` | 简化 UI：移除图标，仅渲染内容 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 严重 | Gemini 用户无法看到任务完成状态反馈 |
| **工作流中断** | 中等 | 用户不知道 AI 是否认为任务已完成 |
| **重试循环** | 中等 | 不必要的重试导致响应延迟和资源浪费 |
| **UI 显示问题** | 低 | AttemptCompletion 输出无法正确格式化 |

## 经验教训

### 1. 工具注入逻辑应基于模型标识而非提供商类型

使用 provider 类型来判断是否注入特定工具是不可靠的，因为同一个提供商可能有多种不同的模型。应该直接检查 modelId 来确定模型特性。

**行动项**: 建立基于模型名称模式匹配的工具注入规范。

### 2. 工具配置的双重检查机制

selectedTools 和 initialActiveTools 的区别容易被忽略，导致工具虽然可用但未被激活。需要确保两个配置保持一致。

**行动项**: 添加工具配置验证逻辑，确保 selectedTools 中的工具也存在于 initialActiveTools 中。

### 3. 重试逻辑需要精确的触发条件

过于宽泛的重试条件会导致不必要的计算开销和用户体验问题。重试应该只在确实需要的情况下触发。

**行动项**: 为所有重试逻辑添加明确的前置条件检查。

### 4. 跨迭代状态追踪的重要性

在多轮对话或重试场景中，需要维护会话级别的状态，而不仅仅是当前轮次的状态。

**行动项**: 建立会话状态管理模式，确保重要状态在多轮交互中正确传递。

## 预防措施

### 短期

- [ ] 添加工具注入的集成测试，覆盖不同模型的工具可用性
- [ ] 为 AttemptCompletion 添加端到端测试，验证从注入到 UI 显示的完整流程
- [ ] 添加 initialActiveTools 和 selectedTools 一致性检查

### 长期

- [ ] 建立基于模型能力的工具管理系统，自动根据模型特性注入合适的工具
- [ ] 实现工具配置的统一管理界面，避免代码中的硬编码逻辑
- [ ] 建立工具开发的标准化流程，包括后端注入、前端渲染和测试覆盖

## 相关文档

- `electron/server.ts` - 主要的工具注入和重试逻辑修复
- `src/components/ChatMessageCard.tsx` - AttemptCompletion 组件集成
- `src/components/ai-elements/attempt-completion-block.tsx` - AttemptCompletion 专用 UI 组件
- `src/components/ai-elements/tool.tsx` - 通用工具 UI 组件改进
- `package.json` - zod 版本更新支持
- `pnpm-lock.yaml` - 依赖锁定文件更新