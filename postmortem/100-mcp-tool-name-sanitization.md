# Postmortem: MCP工具名称未清洗导致OpenAI API验证失败

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-100 |
| **严重级别** | P1 - 高 (API调用失败) |
| **影响范围** | 所有使用含特殊字符工具名的MCP服务器的用户（如Telegram OAuth插件） |
| **发生时间** | 2026-03-09 |
| **持续时间** | < 1天 |
| **修复 Commits** | 1 个 (进行中) |

## 事故描述

当MCP服务器（如Telegram的OpenAI OAuth插件）暴露的工具名称包含斜杠、点号、空格等特殊字符时，这些名称会被直接传入OpenAI API的工具定义中。OpenAI要求工具名称匹配正则 `^[a-zA-Z0-9_-]*$`，因此含有非法字符的工具名会导致API请求失败，抛出 `input name validation error`。

典型的问题工具名示例：
- `oauth/authorize` — 包含斜杠
- `/api/v1/search` — 包含斜杠
- `my.tool` — 包含点号
- `send message` — 包含空格

## 根因分析

### 问题: MCP工具名未经清洗直接用于构建工具ID

**文件**: `electron/mcp-client.ts`, `electron/server.ts`, `electron/tools/toolSearch.ts`

**问题**：系统在构建MCP工具ID时，仅对服务器名调用 `toDnsFormat()` 进行格式化，但工具名（`tool.name`）直接拼接，未做任何清洗处理。

```typescript
// 问题代码 - tool.name 未经清洗
const toolId = `${toDnsFormat(serverName)}__${tool.name}`;
// 若 tool.name = "oauth/authorize"，结果为 "server__oauth/authorize"
// OpenAI API 拒绝此名称
```

**修复**：新增 `sanitizeMCPToolName()` 函数将非法字符替换为下划线，并新增 `buildMCPToolId()` 统一构建工具ID。

```typescript
// 修复代码
export function sanitizeMCPToolName(name: string): string {
    return name
        .replace(/[^a-zA-Z0-9_-]/g, '_') // 将非法字符替换为下划线
        .replace(/_+/g, '_')             // 合并连续下划线
        .replace(/^_|_$/g, '');          // 移除首尾下划线
}

export function buildMCPToolId(server: string, tool: string): string {
    return `${toDnsFormat(server)}__${sanitizeMCPToolName(tool)}`;
}
```

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **API调用失败** | 高 | 使用OpenAI模型时，含特殊字符工具名的MCP工具完全不可用 |
| **Telegram集成** | 高 | Telegram OAuth插件的工具名含斜杠，无法通过OpenAI API调用 |
| **错误信息不明确** | 中 | 用户看到的是 `input name validation error`，难以定位到工具名问题 |

## 经验教训

### 1. 外部数据必须在系统边界进行清洗

MCP工具名来自第三方服务器，属于外部输入。在将其传入下游API之前，必须按目标API的要求进行清洗和验证。

### 2. 统一的ID构建函数防止遗漏

分散在多处的 `${toDnsFormat(serverName)}__${tool.name}` 拼接方式容易遗漏清洗逻辑。使用统一的 `buildMCPToolId()` 函数可以确保所有调用点都经过正确的清洗处理。

### 3. 与PM-090相关联

此问题与 PM-090（OpenAI工具模式验证修复）属于同一类别——OpenAI API对工具定义的严格验证。PM-090修复了JSON Schema格式问题，此次修复了工具名称格式问题。

## 预防措施

### 短期

- [ ] 将所有 `${toDnsFormat(serverName)}__${tool.name}` 调用点替换为 `buildMCPToolId()`
- [ ] 为 `sanitizeMCPToolName` 和 `buildMCPToolId` 添加单元测试（已完成）

### 长期

- [ ] 在MCP工具注册时统一进行名称验证和清洗
- [ ] 建立集成测试覆盖含特殊字符工具名的场景

## 相关文档

- `electron/mcp-client.ts` - MCP客户端管理和工具名清洗函数
- `electron/server.ts` - 服务器端工具ID构建（需替换为 `buildMCPToolId`）
- `electron/tools/toolSearch.ts` - 工具搜索的工具ID构建（需替换为 `buildMCPToolId`）
- PM-090: OpenAI工具模式验证修复 - 同类别的schema验证问题
