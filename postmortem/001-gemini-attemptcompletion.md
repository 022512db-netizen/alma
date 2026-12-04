# Postmortem: Gemini AttemptCompletion 工具激活失败

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-001 |
| **严重级别** | P1 - 高 (核心功能失效) |
| **影响范围** | 所有使用 Gemini 模型的用户 |
| **发生时间** | 2026-01-11 ~ 2026-01-12 |
| **持续时间** | 约 25 小时 |
| **修复时间** | 约 2 小时（8 个 commits） |

## 事故描述

AttemptCompletion 是为 Google Gemini 模型设计的特殊工具，用于帮助 Gemini 正确地标记任务完成状态。由于 Gemini 有时会在完成任务前过早停止生成，该工具强制模型在完成任务时显式调用 `AttemptCompletion`。

然而，该工具存在严重的架构问题导致其从未真正生效：工具被添加到 `selectedTools`（可用工具池）但未被添加到 `initialActiveTools`（实际传递给 LLM 的工具列表）。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-11 23:59 | 首次发现：不必要的重试触发 | `a406ee5` |
| 01-12 00:05 | 修复跨迭代工具调用追踪 | `480e6aa` |
| 01-12 00:14 | 修复 AttemptCompletion 注入逻辑 | `dfe7bc7` |
| 01-12 00:18 | 错误尝试移除 toLowerCase() | `8aa08b4` |
| 01-12 00:18 | 立即回滚上一个提交 | `0b6d449` |
| 01-12 00:23 | **关键修复**：将工具添加到 initialActiveTools | `7d2c2cb` |
| 01-12 00:51 | UI 修复：使用 Response 组件渲染 markdown | `a465392` |
| 01-12 01:05 | UI 修复：移除不必要的图标 | `bfae379` |

## 根因分析

### 主要原因：工具激活机制理解错误

**问题代码位置**: `electron/server.ts`

系统中存在两个工具列表：
- `selectedTools`: 所有可用工具的池
- `initialActiveTools`: 实际传递给 LLM 的工具列表

开发者错误地只将 AttemptCompletion 添加到了 `selectedTools`，而没有添加到 `initialActiveTools`，导致该工具从未被发送给模型。

```typescript
// 错误的实现 - 工具从未被激活
selectedTools['AttemptCompletion'] = attemptCompletionTool;
// 缺少: initialActiveTools.push('AttemptCompletion');
```

### 次要原因

1. **不必要的重试逻辑**：当模型只生成文本响应（无工具调用）时，重试逻辑仍然触发
2. **跨迭代状态丢失**：工具调用状态只在当前迭代中追踪，未跨重试迭代保留
3. **Provider 检测不可靠**：使用 `provider?.type === 'google'` 而非 modelId 检测，导致某些插件提供商的 Gemini 模型无法正确识别

## 复现步骤

1. 配置一个 Gemini 模型 provider
2. 发送一个需要多步操作的复杂任务
3. 观察：模型完成任务但从未调用 AttemptCompletion
4. 观察：系统无法正确识别任务完成状态

## 修复方案

### 1. 工具激活修复 (`7d2c2cb`)

```typescript
// 修复后 - 同时添加到两个列表
if (modelId.toLowerCase().includes('gemini')) {
    selectedTools['AttemptCompletion'] = attemptCompletionTool;
    initialActiveTools.push('AttemptCompletion');  // 关键修复
}
```

### 2. 重试逻辑修复 (`a406ee5`)

```typescript
// 只在有工具调用但缺少 AttemptCompletion 时触发重试
const hasCalledOtherTools = steps.some(step =>
    step.toolCalls?.some(tc => tc.toolName !== 'AttemptCompletion')
);
const hasCalledAttemptCompletion = steps.some(step =>
    step.toolCalls?.some(tc => tc.toolName === 'AttemptCompletion')
);

if (hasCalledOtherTools && !hasCalledAttemptCompletion) {
    // 触发重试
}
```

### 3. 跨迭代追踪修复 (`480e6aa`)

```typescript
let hasCalledOtherToolsInSession = false;

while (retryCount < maxRetries) {
    // ... 执行生成
    if (currentIterationCalledTools) {
        hasCalledOtherToolsInSession = true;
    }
    // 使用 hasCalledOtherToolsInSession 判断是否需要提醒
}
```

### 4. 模型检测修复 (`dfe7bc7`)

```typescript
// 从 provider type 检测改为 modelId 检测
const isGemini = modelId.toLowerCase().includes('gemini');
```

## 引起事故的 Commits

| Commit | 描述 | 类型 |
|--------|------|------|
| 初始实现 | AttemptCompletion 功能初始实现存在架构缺陷 | 设计缺陷 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a406ee5` | 只在有工具调用时触发重试 |
| `480e6aa` | 跨迭代追踪工具调用 |
| `dfe7bc7` | 使用 modelId 检测 Gemini |
| `7d2c2cb` | **关键修复**：添加到 initialActiveTools |
| `a465392` | UI: 使用 Response 组件渲染 |
| `bfae379` | UI: 移除不必要图标 |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能失效** | AttemptCompletion 功能完全无法使用 |
| **API 浪费** | 不必要的重试导致额外 API 调用 |
| **用户体验** | 任务完成状态无法正确识别 |

## 经验教训

### 1. 理解系统架构的重要性

在添加新功能时，必须完全理解涉及的所有组件和数据流。本例中，开发者不了解 `selectedTools` 和 `initialActiveTools` 的区别，导致功能从未生效。

**行动项**: 为复杂系统添加架构文档，明确各组件的职责和数据流。

### 2. 调试日志的价值

最终发现问题是通过添加调试日志：

```typescript
console.log('[DEBUG] Tools passed to LLM:', initialActiveTools);
```

**行动项**: 为关键流程添加可配置的调试日志。

### 3. 模型检测应基于 modelId

使用 provider type 检测模型类型是脆弱的，因为插件提供商可能有不同的类型定义。

**行动项**: 统一使用 `modelId.toLowerCase().includes()` 进行模型检测。

### 4. 状态追踪需要考虑完整生命周期

在重试循环中，状态需要跨迭代保持，而不是在每次迭代中重置。

**行动项**: 审查所有重试/循环逻辑，确保状态追踪覆盖完整生命周期。

## 预防措施

### 短期

- [ ] 添加单元测试验证 AttemptCompletion 工具被正确传递给 LLM
- [ ] 添加集成测试验证 Gemini 模型的重试逻辑

### 长期

- [ ] 建立工具系统架构文档
- [ ] 实现工具激活状态的可观测性（日志/指标）
- [ ] 添加 E2E 测试覆盖 Gemini 特定功能

## 相关文档

- `electron/server.ts` - 主要修改文件
- `src/components/ai-elements/attempt-completion-block.tsx` - UI 组件
