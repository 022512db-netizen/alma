# Postmortem: 服务超时和资源管理优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-072 |
| **严重级别** | P2 - 中等 (性能和用户体验问题) |
| **影响范围** | 所有使用长时间运行工具的用户和群组巡逻功能的用户 |
| **发生时间** | 2026-02-15 |
| **持续时间** | 约 20 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

系统在处理长时间运行的工具调用和群组巡逻功能时出现了资源管理和用户体验问题：

1. **生成超时过短**：基础3分钟和工具6分钟的空闲超时对于长时间运行的任务（如图像处理、pip安装、音乐生成）不够充足，导致用户操作被意外中断
2. **活动状态未刷新**：工具调用期间和生成完成时未正确更新活动时间戳，造成正在进行的操作被错误判定为空闲
3. **群组巡逻冲突**：同时处理多个群组时容易产生上下文混乱，导致回复发送到错误的群组
4. **缺乏上下文验证**：群组回复缺少足够的上下文理解验证，可能产生不相关或错误的回复

这些问题影响了用户使用长时间运行工具的体验，并可能在群组场景中造成消息错乱。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-15 21:22 | 修复群组巡逻并发问题 | `47f23cf8` |
| 02-15 21:42 | **主要修复**：扩展超时时间和活动状态刷新 | `203f862e` |

## 根因分析

### 问题 1: 生成空闲超时设置不合理

**文件**: `electron/channels/message-bridge.ts`

**问题**：原有的3分钟基础超时和6分钟工具超时对于现代AI工具的实际使用场景过于保守，特别是对于图像处理、包安装、复杂计算等长时间运行的任务。

```typescript
// 问题代码
const GENERATION_IDLE_TIMEOUT_BASE_MS = 3 * 60 * 1000;
const GENERATION_IDLE_TIMEOUT_TOOL_MS = 6 * 60 * 1000;
```

**修复**：基于实际使用场景调整超时时间，基础超时延长到5分钟，工具超时延长到15分钟，以适应现实中的长时间运行任务。

```typescript
// 修复代码
const GENERATION_IDLE_TIMEOUT_BASE_MS = 5 * 60 * 1000;
const GENERATION_IDLE_TIMEOUT_TOOL_MS = 15 * 60 * 1000;
```

### 问题 2: 工具活动期间未刷新活动时间戳

**文件**: `electron/channels/message-bridge.ts`

**问题**：在工具调用开始时，系统没有更新 `lastActivity` 时间戳，导致长时间运行的工具可能在执行期间被超时机制错误终止。

```typescript
// 问题代码
const toolName = delta.part.toolInvocation?.toolName || delta.part.toolName || 'unknown';
gen.toolStatus.push(`🔧 Using: ${toolName}`);
debugLog('[MessageBridge] Tool detected via delta:', toolName, 'partType:', delta.part?.type);
```

**修复**：在检测到工具调用时立即刷新活动时间戳，确保工具执行期间不会被超时机制中断。

```typescript
// 修复代码
const toolName = delta.part.toolInvocation?.toolName || delta.part.toolName || 'unknown';
gen.toolStatus.push(`🔧 Using: ${toolName}`);
gen.lastActivity = Date.now(); // Keep alive during tool execution
debugLog('[MessageBridge] Tool detected via delta:', toolName, 'partType:', delta.part?.type);
```

### 问题 3: 生成完成时未更新活动时间戳

**文件**: `electron/channels/message-bridge.ts`

**问题**：`handleGenerationCompleted` 函数处理生成完成事件时，没有刷新活动时间戳，可能导致后续步骤被过早超时。

```typescript
// 问题代码
private async handleGenerationCompleted(data: { threadId: string }): Promise<void> {
    const gen = this.activeGenerations.get(data.threadId);
    debugLog('[MessageBridge] handleGenerationCompleted called for:', data.threadId, 'gen exists:', !!gen);
```

**修复**：在生成完成时刷新活动时间戳，确保多步骤操作的连续性。

```typescript
// 修复代码
private async handleGenerationCompleted(data: { threadId: string }): Promise<void> {
    const gen = this.activeGenerations.get(data.threadId);
    // Refresh idle timeout — generation step completed (tool result returned or final text)
    if (gen) gen.lastActivity = Date.now();
    debugLog('[MessageBridge] handleGenerationCompleted called for:', data.threadId, 'gen exists:', !!gen);
```

### 问题 4: 群组巡逻并发处理过多

**文件**: `electron/services/heartbeatService.ts`

**问题**：每次巡逻处理2个群组容易造成上下文混乱，AI可能在处理多个群组时产生回复错位或内容混淆。

```typescript
// 问题代码
maxGroupsPerTick: 2,
```

**修复**：将每次巡逻的群组数量减少到1个，确保专注处理单一群组上下文。

```typescript
// 修复代码
maxGroupsPerTick: 1,
```

### 问题 5: 群组回复缺乏上下文验证规则

**文件**: `electron/services/heartbeatService.ts`

**问题**：原有的群组回复规则不够严格，缺少对上下文理解和群组ID验证的要求，可能导致不相关或发送到错误群组的回复。

```typescript
// 问题代码
groupStatusText = `...\n13. If no one is talking to you or asking questions, DO NOTHING — silence is always better than spam`;
```

**修复**：增加三条关键验证规则，要求完全理解上下文、验证chatId匹配、不确定时保持沉默。

```typescript
// 修复代码
groupStatusText = `...\n13. If no one is talking to you or asking questions, DO NOTHING — silence is always better than spam
14. NEVER respond if you don't fully understand the conversation context — saying something irrelevant or confused is WORSE than staying silent
15. Double-check that the chatId you're sending to MATCHES the group whose conversation you're responding to — NEVER mix up groups
16. If you're unsure whether your response adds value, DON'T SEND IT`;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `47f23cf8` | 减少群组巡逻并发数量并强化上下文规则 |
| `203f862e` | **主要修复**：扩展生成空闲超时并在工具活动时刷新状态 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作中断** | 中等 | 长时间运行的工具操作可能被过早超时终止 |
| **用户体验** | 中等 | 需要重新发起被中断的长时间任务 |
| **群组混乱** | 中等 | 可能出现回复发送到错误群组的情况 |
| **无关回复** | 低 | 群组中可能收到缺乏上下文的不相关回复 |

## 经验教训

### 1. 超时配置应基于实际使用场景

超时时间的设置需要基于真实的工具执行时间数据，而不是过于保守的估值。现代AI工具包括图像处理、包安装、复杂计算等任务往往需要更长的执行时间。

**行动项**: 建立工具执行时间监控，定期评估和调整超时配置。

### 2. 活动状态追踪需要覆盖完整生命周期

长时间运行的操作需要在关键节点（开始、进行中、完成）都正确更新活动时间戳，防止被超时机制误判为空闲状态。

**行动项**: 审查所有长时间运行操作的活动状态更新逻辑。

### 3. 并发处理应优先保证质量而非数量

在上下文敏感的场景（如群组对话）中，减少并发处理数量可以显著提高响应质量和准确性，避免上下文混乱。

**行动项**: 对所有多任务并发场景进行质量vs效率的权衡评估。

## 预防措施

### 短期

- [ ] 监控长时间工具调用的执行时间分布，验证15分钟超时的合理性
- [ ] 添加群组回复质量监控，检测上下文不匹配的回复
- [ ] 增加活动时间戳更新的日志记录

### 长期

- [ ] 实现基于工具类型的动态超时配置
- [ ] 建立群组上下文理解质量评估机制
- [ ] 设计更智能的并发控制策略，支持基于任务复杂度的动态调度

## 相关文档

- `electron/channels/message-bridge.ts` - 消息处理和超时管理
- `electron/services/heartbeatService.ts` - 群组巡逻服务配置