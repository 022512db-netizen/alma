# Postmortem: 插件提供商用量统计解析问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-039 |
| **严重级别** | P2 - 中等 (数据准确性问题) |
| **影响范围** | 所有使用插件提供商的用户的用量统计 |
| **发生时间** | 2026-01-18 |
| **持续时间** | 约 5 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

插件提供商的用量统计功能存在严重的解析问题，导致成本计算错误和提供商信息显示不准确。具体表现为：

1. **成本显示为 $0**：插件提供商的所有模型调用成本都显示为 $0，而不是真实的 API 调用费用
2. **提供商名称错误**：插件提供商在统计中显示为 "plugin" 而不是实际的提供商名称
3. **价格查找失败**：系统无法正确匹配插件提供商的模型与 models.dev API 缓存中的价格信息

这个问题影响了用户对 AI 使用成本的准确了解，可能导致预算管理错误。虽然不影响核心功能，但对于成本敏感的用户来说是一个重要问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 18:01:12 | 修复插件提供商价格查找逻辑 | `367ec2a` |
| 18:06:15 | **主要修复**：完整重构模型字符串解析 | `0c268e1` |

## 根因分析

### 问题 1: 模型字符串解析逻辑错误

**文件**: `electron/server.ts`

**问题**：系统使用简单的字符串分割来解析模型标识符，但插件提供商使用复杂的四段式格式 `plugin:pluginId:providerLocalId:modelId`，而代码只取第一段作为提供商 ID。

```typescript
// 问题代码
const [pId, mId] = row.model.includes(':') ? [row.model.split(':')[0], row.model.split(':').slice(1).join(':')] : ['', row.model];
```

这导致插件提供商的 `pId` 始终为 "plugin"，而不是实际的插件 ID，无法正确识别具体的提供商。

**修复**：使用专门的 `parseModelString()` 函数来正确解析复杂的模型标识符格式。

```typescript
// 修复代码
const parsedModel = parseModelString(row.model);
const pId = parsedModel?.providerId || '';
const mId = parsedModel?.modelId || row.model;
```

### 问题 2: 插件提供商价格查找策略错误

**文件**: `electron/server.ts`

**问题**：插件提供商的价格查找直接使用提供商 ID（"plugin"）而不是底层的 SDK 类型（如 "openai", "anthropic", "google"），导致无法在 models.dev API 缓存中找到对应的价格信息。

```typescript
// 问题代码
pricingCache.set(row.model, getModelPricingSync(mId, pId));
```

**修复**：对插件提供商使用 `providerRegistry.getSDKType()` 获取实际的 SDK 类型用于价格查找。

```typescript
// 修复代码
const isPluginProv = providerRegistry.isPluginProvider(pId);
const provider = providerMap.get(pId);

if (isPluginProv) {
    try {
        providerTypeForPricing = providerRegistry.getSDKType(pId);
    } catch {
        providerTypeForPricing = '';
    }
} else if (provider) {
    providerTypeForPricing = provider.type;
}

pricingCache.set(row.model, getModelPricingSync(mId, providerTypeForPricing || undefined));
```

### 问题 3: 提供商信息获取不完整

**文件**: `electron/server.ts`

**问题**：统计报表中的提供商名称和类型信息只从数据库提供商映射中获取，没有处理注册的插件提供商。

```typescript
// 问题代码
const provider = providerMap.get(msgProviderId);
providerName: provider?.name || msgProviderId,
providerType: provider?.type || 'unknown',
```

**修复**：增加对插件提供商的特殊处理，从提供商注册表中获取正确的名称和类型。

```typescript
// 修复代码
const isPluginProv = msgProviderId ? providerRegistry.isPluginProvider(msgProviderId) : false;
let providerName = dbProvider?.name || msgProviderId || 'unknown';
let providerType: string = dbProvider?.type || 'unknown';

if (isPluginProv) {
    const registeredProvider = providerRegistry.get(msgProviderId);
    if (registeredProvider) {
        providerName = registeredProvider.definition.name;
        providerType = 'plugin';
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `367ec2a` | 初步修复：为插件提供商价格查找使用 SDK 类型 |
| `0c268e1` | **完整修复**：重构模型解析和提供商信息处理逻辑 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **成本信息错误** | 高 | 插件提供商的所有调用显示为 $0 成本 |
| **提供商识别错误** | 中 | 插件提供商显示为通用的 "plugin" 而非具体名称 |
| **预算管理影响** | 中 | 用户无法准确评估插件提供商的使用成本 |
| **统计报表准确性** | 中 | 用量统计报表中的提供商信息不准确 |

## 经验教训

### 1. 复杂数据格式需要专门的解析函数

简单的字符串分割无法处理复杂的层级标识符格式。对于插件提供商的四段式格式 `plugin:pluginId:providerLocalId:modelId`，应该使用专门的解析函数。

**行动项**: 审查所有模型字符串解析位置，确保使用 `parseModelString()` 函数。

### 2. 多数据源的统一处理策略

系统同时支持数据库提供商和注册的插件提供商，需要建立统一的信息获取策略，而不是只依赖单一数据源。

**行动项**: 建立提供商信息获取的统一接口，封装多数据源的查找逻辑。

### 3. 价格查找需要考虑提供商类型映射

插件提供商使用底层的 SDK 类型进行价格查找，而不是插件 ID。需要建立正确的类型映射关系。

**行动项**: 为价格查找建立提供商类型映射规则，确保插件提供商和直接提供商都能正确查找价格。

### 4. 错误处理的重要性

获取 SDK 类型等操作可能失败，需要适当的错误处理和降级策略。

**行动项**: 为所有提供商注册表操作添加错误处理和日志记录。

## 预防措施

### 短期

- [ ] 添加插件提供商用量统计的自动化测试
- [ ] 增加模型字符串解析的单元测试覆盖
- [ ] 为价格查找添加调试日志，便于问题诊断

### 长期

- [ ] 重构提供商信息管理，建立统一的提供商元数据接口
- [ ] 实现价格查找的缓存验证机制
- [ ] 建立用量统计准确性的监控和告警

## 架构建议

### 推荐的提供商信息获取模式

```
用量统计请求
    │
    ├─ 解析模型字符串 (parseModelString)
    │       │
    │       ├─ 获取提供商 ID 和模型 ID
    │       │
    │       └─ 判断提供商类型
    │
    ├─ 统一提供商信息查询
    │       │
    │       ├─ 数据库提供商 → 直接查询
    │       │
    │       └─ 插件提供商 → 注册表查询
    │
    └─ 价格查找
            │
            ├─ 插件提供商 → 使用 SDK 类型
            │
            └─ 直接提供商 → 使用提供商类型
```

## 相关文档

- `electron/server.ts` - 主要修复文件，包含用量统计的完整逻辑
- 提供商注册表相关模块 - 插件提供商信息管理
- 模型字符串解析函数 - `parseModelString()` 实现