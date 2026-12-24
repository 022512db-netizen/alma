# Postmortem: OpenAI工具模式验证修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-090 |
| **严重级别** | P1 - 高 (API集成失败) |
| **影响范围** | 所有使用OpenAI模型调用工具的用户 |
| **发生时间** | 2026-03-08 |
| **持续时间** | < 1天 (同日修复) |
| **修复 Commits** | 2 个 |

## 事故描述

当用户使用OpenAI的新版模型(如GPT-5.4)进行工具调用时，由于JSON Schema格式不符合OpenAI严格验证要求而导致API请求失败。主要问题包括：

1. **缺少required字段**：AI SDK的zodSchema()生成的JSON Schema在所有属性都可选时会省略`required`字段，但OpenAI API要求该字段必须为数组
2. **缺少properties字段**：对象类型的schema可能缺少`properties`字段，导致严格模式验证失败
3. **嵌套结构不规范**：复杂工具参数的嵌套对象结构未正确规范化

这导致用户在尝试使用工具功能时遇到API调用失败，无法正常完成工具执行任务。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-03-08 00:25:50 | 修复响应API中的工具模式规范化 | `10486ae` |
| 2026-03-08 00:26:29 | 修复服务器端的zodSchema工具模式验证 | `6e4f431` |

## 根因分析

### 问题1: AI SDK zodSchema缺少required字段

**文件**: `electron/server.ts`

**问题**：AI SDK的`zodSchema()`方法在生成JSON Schema时，当所有属性都是可选的情况下会省略`required`字段。但OpenAI的API要求所有object类型的schema都必须包含`required`字段，即使是空数组。

```typescript
// 问题代码 - AI SDK生成的schema可能缺少required字段
const schema = zodSchema(z.object({
  param1: z.string().optional(),
  param2: z.number().optional()
}));
// 生成: { type: 'object', properties: {...} } - 缺少required字段
```

**修复**：添加`ensureSchemaRequired`方法递归遍历所有schema节点，确保每个object类型都包含required字段。

```typescript
// 修复代码
private static ensureSchemaRequired(schema: any): any {
    if (!schema || typeof schema !== 'object') return schema;

    const result = { ...schema };

    if (result.type === 'object' && !('required' in result)) {
        result.required = [];
    }

    if (result.properties) {
        const newProps: Record<string, any> = {};
        for (const [key, value] of Object.entries(result.properties)) {
            newProps[key] = APIServer.ensureSchemaRequired(value);
        }
        result.properties = newProps;
    }

    // 处理数组items和组合器
    if (result.items) {
        result.items = APIServer.ensureSchemaRequired(result.items);
    }

    for (const compositeKey of ['anyOf', 'oneOf', 'allOf']) {
        if (Array.isArray(result[compositeKey])) {
            result[compositeKey] = result[compositeKey].map((s: any) => APIServer.ensureSchemaRequired(s));
        }
    }

    return result;
}
```

### 问题2: zodSchema只读属性无法修改

**文件**: `electron/server.ts`

**问题**：`zodSchema()`返回的对象的`jsonSchema`属性是一个只读getter，无法直接修改规范化后的schema。

```typescript
// 问题代码 - 直接修改会失败
tool.inputSchema.jsonSchema = normalized; // 这不会生效，因为是getter
```

**修复**：使用`Object.defineProperty`重新定义jsonSchema属性为可写的值属性。

```typescript
// 修复代码
Object.defineProperty(tool.inputSchema, 'jsonSchema', {
    value: normalized,
    writable: true,
    configurable: true,
});
```

### 问题3: 响应API缺少schema规范化

**文件**: `electron/responses-api.ts`

**问题**：在响应处理流程中，工具参数的JSON Schema没有经过规范化处理，直接传给OpenAI API导致验证失败。

```typescript
// 问题代码
parameters: (funcTool.parameters || {}) as FunctionParameters,
```

**修复**：添加`normalizeJsonSchema`函数，确保所有object类型schema都包含required和properties字段。

```typescript
// 修复代码
function normalizeJsonSchema(schema: Record<string, unknown>): Record<string, unknown> {
    if (!schema || typeof schema !== 'object') return schema;

    const result = { ...schema };

    if (result.type === 'object') {
        if (result.properties == null) {
            result.properties = {};
        }
        if (result.required == null) {
            result.required = [];
        }
        // 递归处理嵌套属性
        if (typeof result.properties === 'object' && result.properties !== null) {
            const props = result.properties as Record<string, Record<string, unknown>>;
            const normalized: Record<string, Record<string, unknown>> = {};
            for (const [key, value] of Object.entries(props)) {
                normalized[key] = normalizeJsonSchema(value);
            }
            result.properties = normalized;
        }
    }

    return result;
}

// 应用规范化
parameters: normalizeJsonSchema(funcTool.parameters || {}) as FunctionParameters,
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `10486ae` | 在响应API中添加JSON Schema规范化处理 |
| `6e4f431` | 在服务器端添加zodSchema工具模式验证修复 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **API调用失败** | 高 | 使用OpenAI新模型的工具调用请求被拒绝 |
| **工具功能不可用** | 高 | 用户无法使用需要参数的工具功能 |
| **错误信息不明确** | 中 | 用户看到的是OpenAI的schema验证错误，难以理解 |
| **模型兼容性** | 中 | 新版本OpenAI模型(如GPT-5.4)完全无法使用 |

## 经验教训

### 1. 第三方SDK的隐式行为需要验证

AI SDK的`zodSchema()`方法在生成JSON Schema时有隐式的省略行为，这在不同的API提供商之间可能不兼容。需要在集成时进行充分测试。

**行动项**: 建立工具schema的兼容性测试套件，覆盖所有支持的LLM提供商。

### 2. API提供商的严格验证要求会变化

OpenAI的新模型对JSON Schema的验证更加严格，要求所有字段都必须存在。需要建立防御性的规范化机制。

**行动项**: 实现通用的JSON Schema规范化中间件，在所有API调用前进行处理。

### 3. 只读属性的修改需要特殊处理

JavaScript对象的getter属性无法直接修改，需要使用`Object.defineProperty`重新定义。这种边界情况需要在代码审查中重点关注。

**行动项**: 添加ESLint规则检测对可能为只读属性的直接赋值操作。

## 预防措施

### 短期

- [ ] 为所有工具添加schema验证的集成测试
- [ ] 建立OpenAI API调用的错误监控和告警
- [ ] 添加schema规范化的单元测试覆盖

### 长期

- [ ] 实现统一的工具schema管理系统
- [ ] 建立多提供商API兼容性的自动化测试
- [ ] 设计工具注册的schema验证机制

## 相关文档

- `electron/server.ts` - 服务器端工具管理和schema处理
- `electron/responses-api.ts` - 响应API和OpenAI集成
- AI SDK zodSchema文档 - 第三方库的schema生成行为
- OpenAI Function Calling API文档 - 严格模式验证要求