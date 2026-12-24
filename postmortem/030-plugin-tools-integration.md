# Postmortem: 插件工具集成问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-030 |
| **严重级别** | P2 - 中等 (功能性问题) |
| **影响范围** | 所有使用插件工具的用户，特别是 hello-world 等基础插件 |
| **发生时间** | 2026-01-11 |
| **持续时间** | 约 7 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

插件工具集成系统存在两个关键问题，导致插件工具无法正常使用：

1. **API 工具名称格式不兼容**：插件工具 ID 使用 `pluginId.toolName` 格式（包含 `.` 字符），但 API 要求工具名称必须匹配 `^[a-zA-Z0-9_-]+$` 正则模式，导致工具注册失败
2. **参数 Schema 类型处理错误**：系统假设所有插件工具参数都是 Zod Schema，直接调用 `zodSchema()` 函数，但插件可以使用纯 JSON Schema 对象注册工具，导致 "Cannot read properties of undefined (reading 'typeName')" 运行时错误

这些问题导致用户无法使用任何插件工具功能，严重影响了插件生态系统的可用性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-11 23:43 | 修复 JSON Schema 参数处理错误 | `fec8457` |
| 01-11 23:50 | 修复 API 工具名称格式问题 | `b070ba3` |

## 根因分析

### 问题 1: API 工具名称格式验证失败

**文件**: `electron/tools/pluginTools.ts`

**问题**：插件工具使用内部 ID 格式 `pluginId.toolName`（如 `hello-world.greet`）直接作为 API 工具名称，但 API 要求工具名称只能包含字母、数字、下划线和连字符，不允许 `.` 字符。

```typescript
// 问题代码
export function getPluginToolsForAISDK(): Record<string, any> {
    const pluginTools = getAllPluginTools();
    const result: Record<string, any> = {};

    for (const pluginTool of pluginTools) {
        // Use the full ID (pluginId.toolName) as the tool name
        result[pluginTool.id] = convertPluginToolToAISDK(pluginTool);
    }

    return result;
}
```

**修复**：引入 API 安全的工具名称转换机制，使用 `plugin--` 前缀和 `--` 分隔符替代 `.`，避免与 MCP 工具的 `__` 分隔符冲突。

```typescript
// 修复代码
const PLUGIN_TOOL_PREFIX = 'plugin--';
const PLUGIN_TOOL_SEPARATOR = '--';

export function pluginToolIdToApiName(toolId: string): string {
    return PLUGIN_TOOL_PREFIX + toolId.replace(/\./g, PLUGIN_TOOL_SEPARATOR);
}

export function getPluginToolsForAISDK(): Record<string, any> {
    const pluginTools = getAllPluginTools();
    const result: Record<string, any> = {};

    for (const pluginTool of pluginTools) {
        // Use API-safe name (replace '.' with '__')
        const apiName = pluginToolIdToApiName(pluginTool.id);
        result[apiName] = convertPluginToolToAISDK(pluginTool);
    }

    return result;
}
```

### 问题 2: Schema 类型检测缺失导致运行时错误

**文件**: `electron/tools/pluginTools.ts`

**问题**：`convertPluginToolToAISDK` 函数假设所有插件工具参数都是 Zod Schema，直接调用 `zodSchema()` 函数。但插件可以使用纯 JSON Schema 对象，当 `zodSchema()` 接收到没有 `_zod` 或 `_def.typeName` 属性的普通 JSON 对象时，会错误地将其视为 Zod v3 并尝试访问 `._def.typeName`，导致运行时错误。

```typescript
// 问题代码
function convertPluginToolToAISDK(pluginTool: RegisteredPluginTool): any {
    return tool({
        description: pluginTool.description,
        inputSchema: zodSchema(pluginTool.parameters), // 假设所有参数都是 Zod Schema
        execute: async (params: unknown) => {
            // ...
        },
    });
}
```

**修复**：添加 Schema 类型检测逻辑，根据参数类型选择正确的包装函数。

```typescript
// 修复代码
function isZodSchema(value: unknown): boolean {
    if (typeof value !== 'object' || value === null) {
        return false;
    }
    // Zod v4 has _zod property, Zod v3 has _def property with typeName
    return '_zod' in value || ('_def' in value && typeof (value as any)._def?.typeName === 'string');
}

function convertParametersToSchema(parameters: any): any {
    if (isZodSchema(parameters)) {
        // It's a Zod schema, use zodSchema wrapper
        return zodSchema(parameters);
    } else {
        // It's a plain JSON Schema object, use jsonSchema wrapper
        return jsonSchema(parameters);
    }
}

function convertPluginToolToAISDK(pluginTool: RegisteredPluginTool): any {
    return tool({
        description: pluginTool.description,
        inputSchema: convertParametersToSchema(pluginTool.parameters),
        execute: async (params: unknown) => {
            // ...
        },
    });
}
```

### 问题 3: 工具 ID 查找逻辑不完整

**文件**: `electron/tools/pluginTools.ts`

**问题**：`getPluginToolForAISDK` 和 `isPluginToolId` 函数只支持内部 ID 格式，无法处理 API 名称格式的工具查找。

```typescript
// 问题代码
export function isPluginToolId(toolId: string): boolean {
    // Plugin tool IDs contain a dot (pluginId.toolName)
    return toolId.includes('.') && getPluginTool(toolId) !== undefined;
}
```

**修复**：增加对 API 名称格式的支持，实现双向兼容。

```typescript
// 修复代码
export function isPluginToolId(toolId: string): boolean {
    // Check API format (starts with 'plugin--')
    if (isPluginToolApiName(toolId)) {
        return getPluginTool(apiNameToPluginToolId(toolId)) !== undefined;
    }
    // Check internal format (with '.')
    if (toolId.includes('.')) {
        return getPluginTool(toolId) !== undefined;
    }
    return false;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fec8457` | 修复 JSON Schema 参数处理，添加类型检测和转换逻辑 |
| `b070ba3` | 修复 API 工具名称格式，实现内部 ID 到 API 名称的转换 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 高 | 所有插件工具无法注册和调用 |
| **运行时错误** | 高 | 使用 JSON Schema 的插件工具导致应用崩溃 |
| **开发者困惑** | 中 | 插件开发者无法理解工具注册失败原因 |
| **生态系统影响** | 中 | 插件生态系统发展受阻 |

## 经验教训

### 1. 类型假设导致的脆弱性

在处理外部数据时，不应假设数据格式总是符合预期。插件系统需要支持多种 Schema 格式，但代码假设所有参数都是 Zod Schema，导致处理 JSON Schema 时出错。

**行动项**: 建立输入数据类型检测的标准模式，在处理前验证数据类型。

### 2. API 契约验证不足

工具名称的 API 格式要求没有在开发阶段充分验证，导致运行时才发现格式不兼容问题。需要在集成测试中覆盖 API 格式验证。

**行动项**: 添加 API 格式验证的单元测试，确保工具名称符合规范。

### 3. 命名空间冲突风险

插件工具和 MCP 工具使用不同的命名约定，需要明确的命名空间隔离机制避免冲突。使用不同的分隔符（`--` vs `__`）是一个好的实践。

**行动项**: 建立工具命名空间管理规范，文档化不同工具类型的命名约定。

## 预防措施

### 短期

- [ ] 添加插件工具注册的集成测试，覆盖不同 Schema 类型
- [ ] 实现工具名称格式验证的单元测试
- [ ] 添加 API 名称转换功能的测试用例

### 长期

- [ ] 建立插件工具的类型安全框架，编译时检测 Schema 类型
- [ ] 实现插件工具的注册验证机制，在注册时检查格式合规性
- [ ] 创建插件开发者文档，说明 Schema 格式要求和最佳实践

## 相关文档

- `electron/tools/pluginTools.ts` - 插件工具集成主要逻辑
- `electron/plugins/context.ts` - 插件上下文和工具注册
- AI SDK 工具格式规范 - 外部 API 依赖