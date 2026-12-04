# Postmortem: 模型ID解析和配置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-095 |
| **严重级别** | P1 - 高 (关键功能完全失效) |
| **影响范围** | 所有使用定时任务和后台代理执行的功能，包括 Mission Executor 和 cron jobs |
| **发生时间** | 2026-03-08 01:57:21 ~ 2026-03-08 16:03:23 |
| **持续时间** | 约 14 小时 6 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

系统中存在模型ID格式不一致的问题，导致后台任务和代理执行完全失效。数据库中存储的默认模型ID为不带提供商前缀的格式（如 `claude-opus-4-6`），但多个核心组件期望的是带前缀的格式（如 `providerId:modelName`）。这种格式不匹配导致：

1. **Mission Executor 完全失效**：无法解析模型ID，所有后台代理任务无法启动
2. **WebSocket 生成请求失败**：所有来自数据库设置的模型配置无法被正确解析
3. **定时任务全部中断**：cron jobs 因为模型格式错误而无法执行，抛出"Invalid model format"错误

这是一个影响系统核心功能的严重问题，导致所有自动化和后台处理能力完全丧失。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 01:57 | 修复 MissionExecutor 使用数据库默认模型 | `c9febf47` |
| 03-08 02:00 | 修复 MissionExecutor 无前缀模型ID解析 | `ac96089d` |
| 03-08 16:03 | **主要修复**：WebSocket 和 generateChatResponse 模型解析 | `d1865fec` |

## 根因分析

### 核心问题：模型ID存储格式与解析格式不一致

系统中存在两种模型ID格式：
- **数据库存储格式**：`claude-opus-4-6` （无前缀）
- **解析期望格式**：`providerId:modelName` （带前缀）

这种不一致导致 `parseModelString()` 函数返回 `null`，触发连锁失败。

### 问题 1：MissionExecutor 缺少模型获取机制

**文件**: `electron/services/missionExecutorService.ts`

**问题**：MissionExecutor 调用 `executeAgentInBackgroundWithCurrentModel`，该函数需要活跃的线程上下文来获取当前模型，但后台服务没有这样的上下文。

```typescript
// 问题代码
const started = executeAgentInBackgroundWithCurrentModel(task);
if (!started) {
    goal.status = 'pending';
    logMission(mission, `Failed to start agent for Goal #${goal.id} — no model available`, 'agent-fail');
    console.error(`[MissionExecutor] Failed to start agent for ${mission.id} goal #${goal.id}`);
    return false;
}
```

**修复**：添加 `getDefaultModel()` 函数从数据库设置读取默认模型，并使用 `executeAgentInBackground` 直接传递模型对象。

```typescript
// 修复代码
async function getDefaultModel() {
    try {
        const settingsRow = databaseService.getSettings();
        if (!settingsRow) return null;
        const settings = JSON.parse(settingsRow.settingsData);
        const defaultModelStr: string | undefined = settings?.chat?.defaultModel;
        if (!defaultModelStr || !defaultModelStr.includes(':')) return null;
        const [providerId, modelId] = defaultModelStr.split(':');
        return await getAIModelByProviderId(providerId, modelId);
    } catch (err) {
        console.error('[MissionExecutor] Failed to get default model:', err);
        return null;
    }
}

// Get default model and execute agent
const model = await getDefaultModel();
if (!model) {
    goal.status = 'pending';
    mission.agents.pop(); // Remove the agent entry we just added
    logMission(mission, `Failed to start agent for Goal #${goal.id} — no model available`, 'agent-fail');
    console.error(`[MissionExecutor] Failed to start agent for ${mission.id} goal #${goal.id} — no model`);
    return false;
}

executeAgentInBackground(task, model);
```

### 问题 2：无前缀模型ID解析失败

**文件**: `electron/services/missionExecutorService.ts`

**问题**：数据库中的默认模型存储为 `claude-opus-4-6`（无前缀），但代码假设格式为 `providerId:modelId`，导致解析失败。

```typescript
// 问题代码
const defaultModelStr: string | undefined = settings?.chat?.defaultModel;
if (!defaultModelStr || !defaultModelStr.includes(':')) return null;
const [providerId, modelId] = defaultModelStr.split(':');
```

**修复**：添加对无前缀模型ID的处理，通过查询提供商表找到匹配的启用提供商。

```typescript
// 修复代码
let providerId: string;
let modelId: string;

if (defaultModelStr.includes(':')) {
    // Format: providerId:modelId
    [providerId, modelId] = defaultModelStr.split(':');
} else {
    // Format: just modelId — need to find matching provider
    modelId = defaultModelStr;
    const sqlite = databaseService.getSqlite();
    if (!sqlite) return null;
    const row = sqlite
        .prepare(
            `SELECT id FROM providers
             WHERE enabled = 1 AND api_key != '' AND api_key != 'dummy'
             AND (models LIKE ? OR available_models LIKE ?)
             LIMIT 1`
        )
        .get(`%${modelId}%`, `%${modelId}%`) as { id: string } | undefined;
    if (!row) {
        console.error(`[MissionExecutor] No provider found for model: ${modelId}`);
        return null;
    }
    providerId = row.id;
}
```

### 问题 3：WebSocket 和 generateChatResponse 模型解析失败

**文件**: `electron/server.ts`

**问题**：`parseModelString()` 函数遇到无前缀模型ID时返回 `null`，导致所有后续处理失败并抛出错误。

```typescript
// 问题代码
const parsedModel = parseModelString(model);
if (!parsedModel) {
    throw new Error(`Invalid model format. Expected format: providerId:modelName, got: "${model}"`);
}
```

**修复**：添加 `resolveUnprefixedModel()` 方法和回退机制，在 WebSocket 处理器和 `generateChatResponse` 中都进行模型解析。

```typescript
// 修复代码 - resolveUnprefixedModel 方法
resolveUnprefixedModel(modelId: string): string | null {
    try {
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return null;
        const row = sqlite
            .prepare(
                `SELECT id FROM providers
                 WHERE enabled = 1 AND api_key != '' AND api_key != 'dummy'
                 AND (models LIKE ? OR available_models LIKE ?)
                 LIMIT 1`
            )
            .get(`%${modelId}%`, `%${modelId}%`) as { id: string } | undefined;
        if (row) {
            return `${row.id}:${modelId}`;
        }
        return null;
    } catch {
        return null;
    }
}

// WebSocket 处理器中的预解析
if (model && !model.includes(':')) {
    const resolvedModel = this.resolveUnprefixedModel(model);
    if (resolvedModel) {
        console.log(`[WS] Resolved unprefixed model "${model}" → "${resolvedModel}"`);
        model = resolvedModel;
    }
}

// generateChatResponse 中的回退机制
let parsedModel = parseModelString(model);
if (!parsedModel) {
    // Try to resolve unprefixed model ID by finding matching provider
    const resolved = this.resolveUnprefixedModel(model);
    if (resolved) {
        console.log(`[Generation] Resolved unprefixed model "${model}" → "${resolved}"`);
        parsedModel = parseModelString(resolved);
    }
    if (!parsedModel) {
        throw new Error(`Invalid model format. Expected format: providerId:modelName, got: "${model}"`);
    }
}
```

## 复现步骤

1. 在数据库中设置默认模型为无前缀格式（如 `claude-opus-4-6`）
2. 启动 Mission Executor 服务
3. 创建任何需要后台代理执行的任务
4. 观察：
   - MissionExecutor 无法启动代理，报告"no model available"
   - WebSocket 生成请求失败，抛出"Invalid model format"错误
   - 所有 cron jobs 停止工作

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c9febf47` | 添加从数据库设置读取默认模型的机制 |
| `ac96089d` | 实现无前缀模型ID的提供商查询解析 |
| `d1865fec` | **主要修复**：统一解决 WebSocket 和 generateChatResponse 的模型解析问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | Mission Executor 无法执行任何后台任务 |
| **自动化中断** | 严重 | 所有 cron jobs 和定时任务停止工作 |
| **WebSocket 错误** | 高 | 使用默认模型的 WebSocket 请求全部失败 |
| **系统稳定性** | 高 | 后台服务持续报错，影响整体系统健康 |

## 经验教训

### 1. 数据格式标准化的重要性

在系统中存在多种数据表示格式时，必须建立明确的标准化机制。模型ID的存储格式与解析格式不一致是这次事故的根本原因。

**行动项**: 建立数据格式标准文档，统一所有模型ID的存储和使用格式。

### 2. 后台服务的上下文依赖问题

后台服务不应该依赖前端线程上下文来获取必要的配置信息。`executeAgentInBackgroundWithCurrentModel` 的设计假设存在活跃上下文，但这在后台服务中不成立。

**行动项**: 审查所有后台服务，确保它们有独立的配置获取机制。

### 3. 健壮的解析和回退机制

关键的解析函数应该提供回退机制，而不是在遇到意外格式时直接失败。特别是在处理用户配置数据时。

**行动项**: 为所有数据解析函数添加容错和回退机制。

### 4. 异步函数的正确使用

将同步函数改为异步函数时，必须确保所有调用点也相应更新。`executeMissionCycle` 需要变为异步以正确等待模型创建。

**行动项**: 建立异步函数迁移的检查清单和测试标准。

## 预防措施

### 短期

- [ ] 添加模型ID格式验证的集成测试
- [ ] 为所有后台服务添加启动时的配置验证
- [ ] 建立模型解析失败的监控告警
- [ ] 审查所有使用 `parseModelString` 的地方，添加回退机制

### 长期

- [ ] 重构模型管理系统，统一存储和使用格式
- [ ] 实现配置迁移机制，自动转换旧格式数据
- [ ] 建立数据格式兼容性测试套件
- [ ] 设计更好的后台服务配置管理架构

## 架构建议

### 推荐的模型ID管理模式

```
数据层
    │
    ├─ 统一存储格式: providerId:modelId
    │       │
    │       ├─ 数据迁移: 自动转换旧格式
    │       │
    │       └─ 验证机制: 存储时验证格式
    │
    ├─ 解析层
    │       │
    │       ├─ parseModelString: 主解析器
    │       │
    │       ├─ resolveUnprefixedModel: 回退解析器
    │       │
    │       └─ 格式验证: 严格验证输入
    │
    └─ 使用层
            │
            ├─ 前端服务: 从上下文获取
            │
            └─ 后台服务: 从数据库直接获取
```

## 相关文档

- `electron/server.ts` - WebSocket 处理和主要生成逻辑
- `electron/services/missionExecutorService.ts` - 后台任务执行服务
- `electron/tools/agentExecutor.ts` - 代理执行器
- `electron/ai-model.ts` - 模型获取和管理
- `electron/database-sqlite.ts` - 数据库服务