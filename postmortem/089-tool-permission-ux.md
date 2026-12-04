# Postmortem: 工具权限管理用户体验

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-089 |
| **严重级别** | P2 - 中等 (用户体验问题) |
| **影响范围** | 所有使用需要权限的工具的用户 |
| **发生时间** | 2026-03-06 |
| **持续时间** | 约 7 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

工具权限管理系统存在多个用户体验问题，主要体现在权限决策的显示和持久化上：

1. **权限选择卡片样式问题**：权限决策显示卡片与下方内容贴合过紧，缺少视觉间隔
2. **权限决策状态丢失**：用户做出的权限决策（允许/拒绝）无法正确持久化到消息中
3. **乐观更新失效**：权限决策的界面反馈不稳定，用户看不到自己的选择结果
4. **频道来源权限控制不准确**：来自外部频道（Telegram、Discord、飞书）的工具调用应该自动跳过权限申请，但检测机制不完善
5. **跨会话权限状态污染**：权限决策状态在不同执行上下文间可能出现混乱

这些问题导致用户在使用需要权限的工具时体验不佳，无法清楚地看到自己的权限选择结果。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-06 03:24:10 | **主要修复**：稳定工具权限 UX 和乐观决策渲染 | `44b63ac0` |
| 03-06 03:31:45 | 修复权限选择卡片下方间距 | `6e87fcc7` |

## 根因分析

### 问题 1: 权限决策数据结构不完整

**文件**: `electron/acp-session-manager.ts`

**问题**：ACP 工具执行结果接口缺少权限决策信息，无法将用户的权限选择传递给前端显示。

```typescript
// 问题代码
export interface ACPToolExecutionResult {
    toolCallId: string;
    output?: unknown;
    isError?: boolean;
    status: string;
    threadId: string;
    providerId: string;
}
```

**修复**：增加权限决策数据结构和转换函数，确保决策信息能完整传递。

```typescript
// 修复代码
export interface PersistedApprovalDecision {
    action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    reason?: string;
    decidedAt: number;
}

export interface ACPToolExecutionResult {
    toolCallId: string;
    output?: unknown;
    isError?: boolean;
    status: string;
    threadId: string;
    providerId: string;
    approvalDecision?: PersistedApprovalDecision;
}

function toPersistedApprovalDecision(approval: { action: PersistedApprovalDecision['action']; denyReason?: string }): PersistedApprovalDecision {
    return {
        action: approval.action,
        reason: approval.denyReason,
        decidedAt: Date.now(),
    };
}
```

### 问题 2: 权限决策无法持久化到消息

**文件**: `electron/server.ts`

**问题**：服务器在处理工具执行结果时，没有将权限决策信息保存到消息的工具部分中。

```typescript
// 问题代码
if (status === 'approval-responded') {
    toolPart.state = 'approval-responded';
} else if (status === 'permission-denied') {
    toolPart.state = 'permission-denied';
    const reasonText = typeof output === 'string' ? output : 'Permission denied';
    toolPart.errorText = `Permission denied (${reasonText})`;
}
```

**修复**：在状态更新时同时保存权限决策信息到工具部分。

```typescript
// 修复代码
if (status === 'approval-responded') {
    toolPart.state = 'approval-responded';
    if (approvalDecision) {
        toolPart.approvalDecision = approvalDecision;
    }
} else if (status === 'permission-denied') {
    toolPart.state = 'permission-denied';
    const reasonText = typeof output === 'string' ? output : 'Permission denied';
    toolPart.errorText = `Permission denied (${reasonText})`;
    if (approvalDecision) {
        toolPart.approvalDecision = approvalDecision;
    }
}
```

### 问题 3: 频道来源权限检测不完善

**文件**: `electron/tool-approval.ts`

**问题**：对于来自外部频道的工具调用，权限跳过检测机制不够完善，只检查活跃映射，没有考虑历史映射。

```typescript
// 问题代码
function shouldSkipApprovalForThread(threadId?: string): boolean {
    if (!threadId) {
        return false;
    }
    try {
        const mapping = channelMappingService.getMappingByThreadId(threadId);
        if (!mapping) {
            return false;
        }
        return mapping.platform === 'telegram' || mapping.platform === 'discord' || mapping.platform === 'feishu';
    } catch (error) {
        console.warn('[ToolApproval] Failed to inspect thread-channel mapping:', error);
        return false;
    }
}
```

**修复**：增加基于元数据源的检测和历史映射回退机制。

```typescript
// 修复代码
function shouldSkipApprovalForChannelSource(input: ToolApprovalRequestInput): boolean {
    const source = typeof input.metadata?.source === 'string' ? input.metadata.source.toLowerCase().trim() : '';
    if (!source) {
        return false;
    }
    return source.startsWith('telegram') || source === 'discord' || source === 'feishu';
}

function shouldSkipApprovalForThread(threadId?: string): boolean {
    if (!threadId) {
        return false;
    }
    try {
        const activeMapping = channelMappingService.getMappingByThreadId(threadId);
        if (activeMapping) {
            return activeMapping.platform === 'telegram' || activeMapping.platform === 'discord' || activeMapping.platform === 'feishu';
        }

        // Fallback to historical mapping (inactive included)
        const anyMapping = channelMappingService.getAnyMappingByThreadId(threadId);
        if (!anyMapping) {
            return false;
        }
        return anyMapping.platform === 'telegram' || anyMapping.platform === 'discord' || anyMapping.platform === 'feishu';
    } catch (error) {
        console.warn('[ToolApproval] Failed to inspect thread-channel mapping:', error);
        return false;
    }
}
```

### 问题 4: Bash 工具权限决策状态管理混乱

**文件**: `electron/server.ts`

**问题**：Bash 工具的权限决策更新缺少专门的状态管理，无法正确应用到最终消息中。

```typescript
// 问题代码
// 缺少 bash 工具权限决策的专门处理逻辑
```

**修复**：增加专门的 Bash 权限决策状态管理和应用机制。

```typescript
// 修复代码
const bashApprovalDecisionsByToolCallId = new Map<string, Record<string, unknown>>();

const applyBashApprovalDecisions = (parts: UIPart[] | undefined) => {
    if (!parts || bashApprovalDecisionsByToolCallId.size === 0) return;
    for (const part of parts) {
        const toolCallId =
            part && typeof part === 'object' && 'toolCallId' in part && typeof (part as { toolCallId?: unknown }).toolCallId === 'string'
                ? ((part as { toolCallId: string }).toolCallId as string)
                : null;
        if (!toolCallId) continue;
        const decision = bashApprovalDecisionsByToolCallId.get(toolCallId);
        if (!decision) continue;
        (part as Record<string, unknown>).approvalDecision = structuredClone(decision);
    }
};
```

### 问题 5: 权限选择卡片样式问题

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：权限选择结果显示卡片缺少下方间距，与后续内容贴合过紧。

```typescript
// 问题代码
<div className="rounded-lg border border-border/65 bg-background/55 px-3 py-2">
```

**修复**：添加下方边距改善视觉效果。

```typescript
// 修复代码
<div className="mb-2 rounded-lg border border-border/65 bg-background/55 px-3 py-2">
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `44b63ac0` | **主要修复**：稳定工具权限 UX 和乐观决策渲染 |
| `6e87fcc7` | 修复权限选择卡片下方间距 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **权限反馈缺失** | 中 | 用户做出权限选择后看不到决策结果 |
| **视觉体验不佳** | 低 | 权限卡片样式紧凑影响阅读 |
| **频道自动化失效** | 中 | 外部频道用户需要手动处理本应自动通过的权限 |
| **状态不一致** | 中 | 权限状态在不同执行上下文间可能混乱 |

## 经验教训

### 1. 用户反馈的完整性至关重要

权限管理这种涉及用户决策的功能，必须确保用户的每一个操作都有清晰、持久的视觉反馈。数据结构设计时就应该考虑状态持久化的需求。

**行动项**: 建立用户交互反馈的设计和实现检查清单。

### 2. 跨模块状态同步需要统一机制

权限决策涉及多个模块（ACP 会话、服务器、前端组件），状态同步机制必须设计得清晰一致，避免在不同执行路径中出现遗漏。

**行动项**: 重构权限状态管理为统一的状态机模式。

### 3. 特殊场景的权限策略需要多层检测

对于来自外部频道的请求，应该建立多层检测机制（元数据检测、活跃映射检测、历史映射回退），确保策略的鲁棒性。

**行动项**: 建立权限策略决策的优先级文档和测试用例。

## 预防措施

### 短期

- [ ] 添加权限决策状态持久化的集成测试
- [ ] 完善权限跳过策略的单元测试覆盖
- [ ] 添加 UI 组件样式的视觉回归测试

### 长期

- [ ] 重构权限管理为统一的状态机架构
- [ ] 实现权限决策历史的审计日志
- [ ] 建立用户交互反馈的设计系统规范

## 相关文档

- `electron/acp-session-manager.ts` - ACP 会话管理和权限决策数据结构
- `electron/server.ts` - 服务器端权限状态处理和 Bash 工具集成
- `electron/tool-approval.ts` - 工具权限申请策略逻辑
- `electron/channels/channel-mapping.ts` - 频道映射服务
- `src/components/ChatMessageCard.tsx` - 权限选择卡片 UI 组件
- `electron/tools/agentExecutor.ts` - 子代理权限上下文传递
- `electron/tools/bash.ts` - Bash 工具权限集成