# Postmortem: OpenAI提供商选项配置修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-037 |
| **严重级别** | P2 - 中等 (功能缺失和用户体验问题) |
| **影响范围** | 所有使用 OpenAI 兼容提供商和自定义 providerOptions 配置的用户 |
| **发生时间** | 2026-01-14 17:09 ~ 2026-01-14 17:26 |
| **持续时间** | 约 17 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

系统中存在两个关键的 OpenAI 提供商配置问题：

1. **缺少 OpenAI 提供商关键选项**：系统没有正确配置 OpenAI 提供商的核心选项，包括提示缓存、存储控制、推理内容等，导致功能缺失和性能问题
2. **用户配置格式不兼容**：用户无法使用扁平化格式配置 providerOptions，必须使用嵌套格式，严重影响用户体验，特别是配置 OpenAI 兼容代理（如 Codex 代理）时

这些问题导致用户在使用 OpenAI 相关功能时遇到缓存失效、状态丢失和配置复杂等问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-14 17:09 | 添加 OpenAI 提供商选项配置 | `8dfcd9a` |
| 01-14 17:26 | 修复用户配置格式自动包装 | `0176ad7` |

## 根因分析

### 问题 1: 缺少 OpenAI 提供商核心配置选项

**文件**: `electron/server.ts`

**问题**：系统完全缺少 OpenAI 提供商的核心配置选项，导致多个功能无法正常工作：
- 提示缓存功能缺失
- Responses API 插件的存储控制缺失
- 推理内容包含配置缺失

```typescript
// 问题代码 - 完全缺少 OpenAI 提供商选项配置
// 在修复前，代码中没有任何 OpenAI 提供商选项的设置
```

**修复**：添加完整的 OpenAI 提供商选项配置，包括缓存、存储控制和推理功能：

```typescript
// 修复代码
const isOpenAIProvider = provider?.type === 'openai' || pluginSdkType === 'openai';
if (isOpenAIProvider) {
    providerOptions.openai = {
        ...(providerOptions.openai || {}),
        // promptCacheKey: 使用 threadId 启用提示缓存
        promptCacheKey: threadId,
    };

    // Responses API 插件的额外选项
    if (isPluginProvider && pluginSdkType === 'openai') {
        const sdkConfig = await providerRegistry.getSDKConfig(providerId);
        if (sdkConfig?.useResponsesAPI) {
            providerOptions.openai = {
                ...providerOptions.openai,
                // store=false: 防止 AI SDK 为无状态模式生成 item_reference
                store: false,
                // include: 请求加密推理内容用于无状态操作
                include: ['reasoning.encrypted_content'],
                // reasoningSummary: 自动生成推理摘要
                reasoningSummary: 'auto',
            };
        }
    }
}
```

### 问题 2: 用户配置格式不兼容

**文件**: `electron/server.ts`

**问题**：系统只支持嵌套格式的用户配置，不支持用户友好的扁平化格式。用户必须使用复杂的嵌套格式如 `{"openai": {"store": false}}`，而不能使用简单的扁平格式如 `{"store": false}`。

```typescript
// 问题代码 - 只支持嵌套格式
for (const [key, value] of Object.entries(enabledModel.providerOptions)) {
    if (typeof value === 'object' && value !== null && !Array.isArray(value)) {
        providerOptions[key] = {
            ...(providerOptions[key] || {}),
            ...value,
        };
    } else {
        providerOptions[key] = value;
    }
}
```

**修复**：添加智能格式检测和自动包装功能，支持扁平化配置：

```typescript
// 修复代码
const userOptions = enabledModel.providerOptions;
const knownProviderKeys = ['openai', 'anthropic', 'google', 'openrouter', 'deepseek', 'azure'];
const hasProviderKey = Object.keys(userOptions).some(key => knownProviderKeys.includes(key));

if (hasProviderKey) {
    // 用户使用嵌套格式，按原方式处理
    // ... 深度合并逻辑
} else {
    // 用户使用扁平格式，自动包装到适当的提供商键中
    const providerKey = pluginSdkType || provider?.type;
    const targetKey = providerKey === 'custom' ? 'openai' : providerKey;
    if (targetKey && knownProviderKeys.includes(targetKey)) {
        providerOptions[targetKey] = {
            ...(providerOptions[targetKey] || {}),
            ...userOptions,
        };
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8dfcd9a` | 添加 OpenAI 提供商选项配置，包括提示缓存和 Responses API 支持 |
| `0176ad7` | 实现用户配置格式自动检测和包装功能 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 高 | OpenAI 提供商缺少提示缓存功能 |
| **状态丢失** | 高 | Responses API 插件可能出现上下文丢失 |
| **配置复杂** | 中 | 用户必须使用复杂的嵌套配置格式 |
| **性能影响** | 中 | 缺少缓存导致重复计算 |
| **推理功能缺失** | 中 | 无法获取加密推理内容和自动摘要 |

## 经验教训

### 1. 功能对等性检查的重要性

在实现多提供商支持时，必须确保每个提供商都有相应的功能配置。本次事故中，OpenAI 提供商的关键功能配置完全缺失，说明缺少系统性的功能对等性检查。

**行动项**: 建立提供商功能配置检查清单，确保所有提供商都有完整的功能支持。

### 2. 用户体验优先的配置设计

技术实现不应该强制用户使用复杂的配置格式。系统应该智能地处理用户输入，提供最佳的用户体验。

**行动项**: 审查所有用户配置接口，实现智能格式检测和自动转换。

### 3. 参考实现的价值

通过参考 opencode 的成熟实现，快速识别和修复了缺失的功能。参考业界最佳实践是避免重复造轮子和功能缺失的有效方法。

**行动项**: 建立业界最佳实践的参考库，定期对比功能完整性。

## 预防措施

### 短期

- [ ] 为所有支持的提供商类型创建功能配置检查清单
- [ ] 添加配置格式兼容性测试用例
- [ ] 实现提供商选项配置的单元测试

### 长期

- [ ] 设计统一的提供商配置管理系统
- [ ] 建立自动化的功能对等性检查流程
- [ ] 实现配置格式的自动迁移和验证机制

## 相关文档

- `electron/server.ts` - 主要修复文件，包含提供商选项配置逻辑
- opencode transform.ts - 参考实现，提供 OpenAI 配置最佳实践
- opencode llm.ts - 参考实现，Responses API 配置模式