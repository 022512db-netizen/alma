# Postmortem: Gemini Proxy JSON Schema 兼容性

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-007 |
| **严重级别** | P1 - 高 (工具功能完全不可用) |
| **影响范围** | 使用 Gemini 插件提供商的用户 |
| **发生时间** | 2026-01-09 |
| **持续时间** | 约 8 小时 |
| **修复 Commits** | 5 个（同一天内） |

## 事故描述

Gemini 代理（将 Anthropic API 格式转换为 Google Gemini API 格式）无法正确处理工具调用。问题表现为：

1. **连接失败**：使用插件提供商的自定义 Google 端点时完全无法连接
2. **工具拒绝**：API 返回验证错误，拒绝包含标准 JSON Schema 字段的工具定义
3. **模型字段冲突**：请求体中包含 model 字段导致 "invalid argument" 错误

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 12:46 | **架构重写**：从 AI SDK 切换到原生 fetch | `cf2675c` |
| 20:06 | 添加 JSON Schema 字段过滤 | `f164a4a` |
| 20:10 | 尝试在请求体中添加 model | `8918917` |
| 20:35 | 从请求体移除 model | `655ca5c` |
| 20:40 | 扩展 JSON Schema 过滤字段列表 | `e5e8bea` |

## 根因分析

### Bug 1: AI SDK 与自定义端点不兼容 (`cf2675c`)

**文件**: `electron/google-anthropic-proxy.ts`

Vercel AI SDK 的 `@ai-sdk/google` 包在构造请求 URL 时有固定的模式，无法与插件提供商的自定义端点配合使用。

```typescript
// 问题：AI SDK 构造固定格式的 URL
import { createGoogleGenerativeAI } from '@ai-sdk/google';
const google = createGoogleGenerativeAI({ apiKey });
// SDK 内部构造 URL: https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent

// 插件提供商需要通过 customFetch 转换 URL
// 但 AI SDK 在调用 customFetch 前已经构造了完整 URL
```

**修复方案**：完全重写为使用原生 `fetch`，手动处理请求格式转换：

```typescript
// 直接使用 Gemini API 格式
interface GeminiRequest {
    contents: GeminiContent[];
    tools?: GeminiTool[];
    // ...
}

// 使用插件的 customFetch 处理 URL 和认证
const response = await customFetch(url, {
    method: 'POST',
    body: JSON.stringify(geminiRequest),
});
```

### Bug 2: JSON Schema 字段不兼容 (`f164a4a`, `e5e8bea`)

Google Gemini API 只支持 JSON Schema 的子集。当工具定义包含标准但不受支持的字段时，API 返回验证错误。

**第一批过滤的字段** (`f164a4a`):
- `$schema`, `$id`, `$ref`
- `definitions`, `$defs`
- `propertyNames`, `additionalProperties`

**第二批扩展** (`e5e8bea`)，新增 30+ 字段：
- 数值约束：`minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf`
- 字符串约束：`minLength`, `maxLength`, `pattern`
- 数组约束：`minItems`, `maxItems`, `uniqueItems`, `additionalItems`
- 对象约束：`minProperties`, `maxProperties`
- 条件逻辑：`if`, `then`, `else`, `not`, `contains`
- 元数据：`examples`, `default`, `deprecated`, `readOnly`, `writeOnly`

```typescript
function stripUnsupportedSchemaFields(schema: Record<string, unknown>): Record<string, unknown> {
    const unsupportedFields = [
        '$schema', '$id', '$ref', 'definitions', '$defs',
        'propertyNames', 'additionalProperties',
        'exclusiveMinimum', 'exclusiveMaximum', 'minimum', 'maximum',
        'minLength', 'maxLength', 'pattern', 'multipleOf',
        'minItems', 'maxItems', 'uniqueItems', 'additionalItems',
        'minProperties', 'maxProperties',
        'if', 'then', 'else', 'not', 'contains', 'const',
        'contentMediaType', 'contentEncoding',
        'examples', 'default', 'deprecated', 'readOnly', 'writeOnly',
    ];

    const cleaned = { ...schema };
    for (const field of unsupportedFields) {
        delete cleaned[field];
    }

    // 递归处理嵌套对象
    if (cleaned.properties) {
        cleaned.properties = Object.fromEntries(
            Object.entries(cleaned.properties).map(([k, v]) =>
                [k, stripUnsupportedSchemaFields(v as Record<string, unknown>)]
            )
        );
    }

    return cleaned;
}
```

### Bug 3: model 字段位置混乱 (`8918917`, `655ca5c`)

开发者在调试 404 错误时，尝试在请求体中添加 `model` 字段，但这导致了新的错误。

**实际情况**：
- 插件提供商通过 URL 路径指定模型（由 customFetch 处理）
- 请求体中的 `model` 字段被 API 视为无效参数

```typescript
// 错误尝试
const request = {
    model: 'gemini-pro',  // 这会导致 "invalid argument" 错误
    contents: [...],
};

// 正确做法
const request = {
    contents: [...],  // model 由 URL 路径指定
};
```

## 复现步骤

### AI SDK 兼容性
1. 配置一个使用自定义端点的 Gemini 插件提供商
2. 尝试发送消息
3. 观察：连接失败或认证错误

### JSON Schema 拒绝
1. 使用 Gemini 模型
2. 调用包含复杂参数定义的工具（如 Claude Code 的内置工具）
3. 观察：API 返回 "Invalid JSON Schema" 错误

## 修复方案

### 完整的 Anthropic → Gemini 转换

```typescript
function convertAnthropicToGemini(
    messages: AnthropicMessage[],
    tools?: AnthropicTool[]
): GeminiRequest {
    // 1. 转换消息格式
    const contents = messages.map(msg => ({
        role: msg.role === 'assistant' ? 'model' : 'user',
        parts: convertParts(msg.content),
    }));

    // 2. 转换工具定义（带 schema 过滤）
    const geminiTools = tools?.map(tool => ({
        functionDeclarations: [{
            name: tool.name,
            description: tool.description,
            parameters: stripUnsupportedSchemaFields(tool.input_schema),
        }],
    }));

    return { contents, tools: geminiTools };
}
```

### 防御性 Schema 处理

```typescript
function sanitizeForGemini(schema: unknown): unknown {
    if (!schema || typeof schema !== 'object') {
        return schema;
    }

    if (Array.isArray(schema)) {
        return schema.map(sanitizeForGemini);
    }

    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(schema)) {
        if (!UNSUPPORTED_FIELDS.has(key)) {
            result[key] = sanitizeForGemini(value);
        }
    }

    return result;
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| AI SDK 选择 | 未测试与自定义端点的兼容性 |
| Schema 过滤 | 未了解 Gemini API 的 JSON Schema 限制 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `cf2675c` | **架构重写**：原生 fetch + 手动格式转换 |
| `f164a4a` | 初始 JSON Schema 过滤（7 字段） |
| `8918917` | （错误尝试）添加 model 到请求体 |
| `655ca5c` | 移除 model 字段 |
| `e5e8bea` | 扩展过滤字段（40+ 字段） |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能不可用** | Gemini 插件提供商完全无法使用工具 |
| **连接失败** | 自定义端点无法连接 |
| **错误消息模糊** | API 错误难以理解 |

## 经验教训

### 1. SDK 与自定义端点的兼容性

使用第三方 SDK 时，必须测试其与非标准配置（自定义端点、代理等）的兼容性。SDK 可能对 URL 格式、请求结构有硬编码假设。

**行动项**: 在集成 SDK 前，审查其对自定义端点的支持。

### 2. API Schema 限制需要文档化

不同的 AI 提供商对 JSON Schema 的支持程度不同。这些差异需要被发现、记录和处理。

**行动项**: 创建各 AI 提供商的 JSON Schema 支持矩阵。

### 3. 迭代调试需要系统性

commits `8918917` 和 `655ca5c` 显示了盲目尝试的问题。应该先理解 API 契约，再进行修改。

**行动项**: 建立 API 集成的调试 checklist。

### 4. 防御性处理外部 API

当与外部 API 交互时，应该假设输入可能包含 API 不支持的内容，并进行预处理。

**行动项**: 为所有 AI 提供商代理添加输入净化层。

## 预防措施

### 短期

- [ ] 添加 Gemini 代理的单元测试
- [ ] 记录各提供商的 JSON Schema 支持
- [ ] 添加请求/响应日志便于调试

### 长期

- [ ] 建立 AI 提供商兼容性测试套件
- [ ] 实现通用的 Schema 适配层
- [ ] 考虑使用 Schema 验证而非静默过滤

## JSON Schema 支持矩阵

| 字段 | OpenAI | Anthropic | Google Gemini |
|------|--------|-----------|---------------|
| type | ✅ | ✅ | ✅ |
| properties | ✅ | ✅ | ✅ |
| required | ✅ | ✅ | ✅ |
| enum | ✅ | ✅ | ✅ |
| description | ✅ | ✅ | ✅ |
| minimum/maximum | ✅ | ✅ | ❌ |
| minLength/maxLength | ✅ | ✅ | ❌ |
| pattern | ✅ | ✅ | ❌ |
| additionalProperties | ✅ | ✅ | ❌ |
| $ref | ✅ | ✅ | ❌ |

## 相关文档

- `electron/google-anthropic-proxy.ts` - Gemini 代理实现
- [Google Gemini API 文档](https://ai.google.dev/docs)
- [JSON Schema 规范](https://json-schema.org/specification.html)
