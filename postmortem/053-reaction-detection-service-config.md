# Postmortem: 反应检测服务配置问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-053 |
| **严重级别** | P2 - 中等 (功能故障) |
| **影响范围** | 所有使用 Telegram 机器人自动反应功能的用户 |
| **发生时间** | 2026-02-10 |
| **持续时间** | 约 35 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Telegram 机器人的自动反应检测功能出现多次配置问题，导致功能完全失效。初始实现使用了错误的内部 API 端点和模型格式，随后尝试直接调用 OpenAI API 但使用了硬编码的配置，最终修复为使用 AI SDK 的统一接口。问题主要表现为：

1. **API 调用失败**：使用错误的端点格式导致模型解析失败
2. **配置硬编码**：直接调用 OpenAI API 忽略了用户的自定义提供商配置
3. **架构不一致**：没有遵循系统其他部分使用 AI SDK 的统一模式

用户在此期间无法收到机器人基于消息情感的自动反应功能。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-10 10:04 | 修复内部 API 问题，改用 OpenAI 直接调用 | `e9f66d8` |
| 02-10 10:12 | 添加动态提供商配置支持 | `560a80b` |
| 02-10 10:38 | **最终修复**：统一使用 AI SDK 接口 | `e5d20ad` |

## 根因分析

### 问题1：错误的内部 API 端点和模型格式

**文件**: `electron/channels/message-bridge.ts`

**问题**：初始实现尝试使用内部的 `/api/chat/completions` 端点，但存在模型格式解析问题，导致 API 调用失败。

```typescript
// 问题代码
const resp = await fetch('http://localhost:23001/api/tool-model');
if (!resp.ok) return;
const toolModel = await resp.json();
if (!toolModel?.model) return;

const chatResp = await fetch('http://localhost:23001/api/chat/completions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
        model: toolModel.model,  // 模型格式可能不正确
        messages: [...],
        max_tokens: 10,
    }),
});
```

**修复**：改为直接调用 OpenAI API 并使用固定的 `gpt-4o-mini` 模型。

```typescript
// 修复代码
const apiKey = this.getOpenAIApiKey();
if (!apiKey) return;

const chatResp = await fetch('https://api.openai.com/v1/chat/completions', {
    method: 'POST',
    headers: {
        'Content-Type': 'application/json',
        'Authorization': `Bearer ${apiKey}`,
    },
    body: JSON.stringify({
        model: 'gpt-4o-mini',
        messages: [...],
        max_tokens: 10,
    }),
});
```

### 问题2：硬编码 OpenAI 配置忽略用户设置

**文件**: `electron/channels/message-bridge.ts`

**问题**：直接调用 OpenAI API 虽然解决了技术问题，但完全忽略了用户可能配置的其他 AI 提供商（如 Anthropic、自定义 OpenAI 兼容服务等）。

```typescript
// 问题代码 - 硬编码 OpenAI
const apiKey = this.getOpenAIApiKey();
if (!apiKey) return;

const chatResp = await fetch('https://api.openai.com/v1/chat/completions', {
    method: 'POST',
    headers: {
        'Content-Type': 'application/json',
        'Authorization': `Bearer ${apiKey}`,
    },
    body: JSON.stringify({
        model: 'gpt-4o-mini',  // 硬编码模型
        // ...
    }),
});
```

**修复**：动态获取用户配置的工具模型和提供商信息，支持多种 AI 提供商类型。

```typescript
// 修复代码 - 动态配置
const toolModelResp = await fetch(`http://localhost:${this.port}/api/tool-model`);
const toolModelData = await toolModelResp.json();
const toolModel = toolModelData?.model;

const colonIdx = toolModel.indexOf(':');
const providerId = toolModel.substring(0, colonIdx);
const modelId = toolModel.substring(colonIdx + 1);

const providersResp = await fetch(`http://localhost:${this.port}/api/providers`);
const providers = await providersResp.json();
const provider = providers.find((p: { id: string }) => p.id === providerId);

// 根据提供商类型使用不同的 API 格式
if (provider.type === 'anthropic') {
    // Anthropic Messages API 格式
} else {
    // OpenAI 兼容格式
}
```

### 问题3：不一致的架构模式和重复代码

**文件**: `electron/channels/message-bridge.ts`

**问题**：系统其他部分都使用统一的 AI SDK 来处理不同 AI 提供商，但反应检测功能自己实现了 API 调用逻辑，导致架构不一致和代码重复。

```typescript
// 问题代码 - 重复实现 API 调用逻辑
if (provider.type === 'anthropic') {
    const chatResp = await fetch(`${baseUrl}/messages`, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            'x-api-key': provider.apiKey,
            'anthropic-version': '2023-06-01',
        },
        body: JSON.stringify({
            model: modelId,
            max_tokens: 10,
            system: '...',
            messages: [{ role: 'user', content: text }],
        }),
    });
} else {
    // OpenAI 兼容格式的实现
}
```

**修复**：使用系统统一的 AI SDK 和工具模型解析函数，保持架构一致性。

```typescript
// 修复代码 - 使用统一的 AI SDK
const { getEffectiveToolModel } = await import('../tool-model');
const { parseModelString } = await import('../model-utils');
const { getAIModelByProviderId } = await import('../ai-model');
const { generateText } = await import('ai');

const toolModelResult = await getEffectiveToolModel();
const parsedModel = parseModelString(toolModelResult.model);
const { providerId, modelId } = parsedModel;
const aiModel = await getAIModelByProviderId(providerId, modelId);

const result = await generateText({
    model: aiModel,
    system: '...',
    prompt: text,
    maxTokens: 10,
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e9f66d8` | 绕过内部 API 问题，直接调用 OpenAI API |
| `560a80b` | 添加动态提供商配置，支持 Anthropic 等多种 AI 服务 |
| `e5d20ad` | **最终修复**：统一使用 AI SDK，保持架构一致性 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 中 | Telegram 机器人无法自动添加情感反应 |
| **配置忽略** | 中 | 用户自定义的 AI 提供商配置被忽略 |
| **体验降级** | 低 | 消息互动体验缺失，但不影响核心聊天功能 |

## 经验教训

### 1. 保持架构一致性

在添加新功能时，应该优先使用系统已有的统一接口和模式，而不是重新实现类似的功能。系统已有完善的 AI SDK 集成和提供商管理，新功能应该复用这些基础设施。

**行动项**: 建立代码审查检查清单，确保新功能使用统一的 AI 接口。

### 2. 避免硬编码配置

直接硬编码特定 AI 提供商的配置违背了系统的灵活性设计原则。用户应该能够使用任何配置的 AI 提供商，包括自托管或企业级服务。

**行动项**: 添加 ESLint 规则检测硬编码的 API 端点和模型名称。

### 3. 使用懒加载导入避免循环依赖

在模块化系统中，直接导入可能会造成循环依赖问题。使用动态 `import()` 可以在需要时加载模块，避免启动时的依赖循环。

**行动项**: 建立模块依赖图，识别和消除潜在的循环依赖。

## 预防措施

### 短期

- [ ] 添加 AI 接口使用的开发者文档和最佳实践
- [ ] 在所有 AI 调用点添加统一的错误处理和日志记录
- [ ] 为反应检测功能添加单元测试覆盖

### 长期

- [ ] 重构 AI 接口为更强类型的 TypeScript API，减少运行时错误
- [ ] 实现 AI 提供商配置的验证和测试工具
- [ ] 建立自动化测试覆盖所有 AI 提供商类型的功能测试

## 相关文档

- `electron/channels/message-bridge.ts` - 主要修复文件，Telegram 机器人消息处理
- `electron/tool-model.ts` - 工具模型配置管理
- `electron/model-utils.ts` - 模型字符串解析工具
- `electron/ai-model.ts` - AI 模型实例化接口