# Postmortem: 心跳服务配置优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-069 |
| **严重级别** | P2 - 中等 (性能和成本优化问题) |
| **影响范围** | 所有启用心跳服务的用户，涉及AI模型调用成本和服务可用性 |
| **发生时间** | 2026-02-13 01:43 ~ 2026-02-13 01:54 |
| **持续时间** | 约 11 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

心跳服务存在多个配置和资源使用问题，导致用户体验受损和运营成本增加：

1. **过度频繁的心跳触发**：默认间隔设置为2分钟，过于频繁，增加了不必要的API调用成本
2. **模型使用不当**：心跳服务使用主模型而非工具模型，造成成本浪费
3. **时间限制过于严格**：活动时间限制导致非工作时间心跳服务完全停止
4. **模型选择逻辑不合理**：日常心跳和深度反思使用相同模型，未根据任务复杂度优化

这些问题导致运营成本增加、服务在非工作时间不可用，以及资源配置不合理。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01:43:18 | 切换心跳服务使用工具模型以节省成本 | `b1bcc404` |
| 01:48:28 | 优化模型选择：日常心跳使用工具模型，反思使用主模型 | `7415f2bd` |
| 01:52:06 | 调整默认心跳间隔从2分钟到15分钟 | `e75a3c3d` |
| 01:54:48 | 移除活动时间限制，心跳服务24/7运行 | `f5b7c439` |

## 根因分析

### 问题1: 模型使用成本过高

**文件**: `electron/services/heartbeatService.ts`

**问题**：心跳服务使用昂贵的主模型进行常规检查，造成不必要的成本浪费

```typescript
// 问题代码
// Get the thread's model
const thread = databaseService.getThreadById(threadId);
const settingsRow = databaseService.getSettings();
const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
const model = thread?.model || settings?.chat?.defaultModel;

if (!model) {
    console.warn('[Heartbeat] No model configured, skipping');
    return;
}
```

**修复**：使用更便宜的工具模型进行常规心跳，仅在需要深度思考的日常反思时使用主模型

```typescript
// 修复代码
// Use tool model for routine heartbeats, main model for daily reflection
const isReflection = reflectionHint.length > 0;
let model: string | null = null;
if (isReflection) {
    // Daily reflection needs stronger reasoning — use main model
    const thread = databaseService.getThreadById(threadId);
    const settingsRow = databaseService.getSettings();
    const settings = settingsRow ? JSON.parse(settingsRow.settingsData) : {};
    model = thread?.model || settings?.chat?.defaultModel || null;
}
if (!model) {
    // Routine heartbeat or fallback — use tool model (cheaper)
    const { getEffectiveToolModel } = await import('../tool-model');
    const toolModelResult = await getEffectiveToolModel();
    model = toolModelResult.model;
}
```

### 问题2: 心跳频率过高

**文件**: `electron/services/heartbeatService.ts`

**问题**：默认心跳间隔设置为2分钟，过于频繁，增加API调用成本和系统负载

```typescript
// 问题代码
const DEFAULT_HEARTBEAT_CONFIG: HeartbeatConfig = {
    enabled: true,
    intervalMinutes: 2,
    activeHoursStart: 8,
    activeHoursEnd: 23,
    groupPatrol: DEFAULT_GROUP_PATROL_CONFIG,
};
```

**修复**：将默认间隔调整为15分钟，平衡响应性和成本

```typescript
// 修复代码
const DEFAULT_HEARTBEAT_CONFIG: HeartbeatConfig = {
    enabled: true,
    intervalMinutes: 15,
    activeHoursStart: 8,
    activeHoursEnd: 23,
    groupPatrol: DEFAULT_GROUP_PATROL_CONFIG,
};
```

### 问题3: 服务可用性受限

**文件**: `electron/services/heartbeatService.ts`

**问题**：活动时间限制导致心跳服务在非工作时间完全停止，影响24/7服务需求

```typescript
// 问题代码
private async tick(): Promise<void> {
    if (!this.isActiveHour()) {
        console.log('[Heartbeat] Outside active hours, skipping');
        return;
    }
    
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
        console.log('[Heartbeat] WebSocket not connected, skipping');
```

**修复**：移除活动时间限制，允许心跳服务24/7运行

```typescript
// 修复代码  
private async tick(): Promise<void> {
    // No active hours restriction — heartbeat runs 24/7

    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
        console.log('[Heartbeat] WebSocket not connected, skipping');
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b1bcc404` | 初始修复：切换使用工具模型降低成本 |
| `7415f2bd` | 智能模型选择：日常心跳用工具模型，反思用主模型 |
| `e75a3c3d` | 频率优化：默认间隔从2分钟调整到15分钟 |
| `f5b7c439` | 可用性提升：移除时间限制，24/7运行 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **成本浪费** | 中 | 过度使用昂贵主模型导致API调用成本增加 |
| **系统负载** | 中 | 2分钟间隔过于频繁，增加系统和网络负载 |
| **服务中断** | 中 | 非工作时间心跳服务停止，影响24/7场景 |
| **资源配置不当** | 低 | 未根据任务复杂度选择合适模型 |

## 经验教训

### 1. 成本优化需要精细化模型选择

在AI服务中，不同任务应该使用不同能力和价位的模型。常规监控任务可以使用便宜的工具模型，复杂推理任务才需要强大的主模型。

**行动项**: 建立模型选择决策矩阵，根据任务复杂度自动选择合适模型。

### 2. 默认配置应该平衡性能和成本

系统默认配置需要仔细考量，过于激进的设置会导致成本快速上升。应该选择保守但合理的默认值。

**行动项**: 审查所有服务的默认配置，建立配置影响评估流程。

### 3. 时间限制需要考虑实际使用场景

不应该基于传统工作时间假设限制服务可用性，现代应用往往需要24/7可用。

**行动项**: 评估所有时间相关限制，提供灵活的配置选项。

## 预防措施

### 短期

- [ ] 添加心跳服务成本监控和告警
- [ ] 实施配置变更的成本影响评估
- [ ] 建立模型使用情况的定期审查机制

### 长期

- [ ] 开发智能模型选择中间件，根据任务自动选择最优模型
- [ ] 实施配置管理系统，支持A/B测试和逐步部署
- [ ] 建立完整的服务监控和性能分析体系

## 相关文档

- `electron/services/heartbeatService.ts` - 心跳服务主要实现文件
- `electron/tool-model.ts` - 工具模型配置和获取逻辑