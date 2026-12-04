# Postmortem: 工具数据解析兼容性

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-045 |
| **严重级别** | P2 - 中等 (功能异常，影响用户体验) |
| **影响范围** | 所有使用动态工具提供商的用户，部分消息回滚功能用户 |
| **发生时间** | 2026-01-24 |
| **持续时间** | 约 1 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

系统在处理来自不同 AI 提供商的工具调用数据时出现解析兼容性问题。主要表现为：

1. **工具名称解析失败**：部分提供商返回的工具名称为对象格式 `{id, name}` 而非字符串，导致工具调用显示异常或崩溃
2. **类型安全缺失**：代码假设工具名称始终为字符串类型，缺乏对不同数据格式的防护性检查
3. **消息回滚功能缺失**：用户无法回滚到特定消息状态，影响工作流程的灵活性

这些问题影响了用户使用动态工具和文件回滚功能的正常体验，特别是在多提供商环境下工具调用的稳定性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-24 17:20 | 修复工具名称对象格式解析 | `297e6a5` |
| 01-24 18:07 | 实现消息回滚功能和立即删除 | `29f67ac` |

## 根因分析

### 问题 1: 工具名称类型假设错误

**文件**: `src/components/ChatMessageCard.tsx`, `src/components/ThreadSearchModal.tsx`

**问题**：代码假设所有提供商返回的 `toolName` 都是字符串类型，但实际上某些提供商返回对象格式 `{id, name}`，导致类型错误和显示异常。

```typescript
// 问题代码 - ChatMessageCard.tsx
const rawToolName = part.type === 'dynamic-tool' ? part.toolName || 'dynamic-tool' : part.type.replace(/^tool-/, '');

// 问题代码 - formatToolNameWithRelativePath 函数
function formatToolNameWithRelativePath(toolName: string): string {
    // Guard against non-string input (can happen with dynamic tool parts)
    if (typeof toolName !== 'string') {
        return String(toolName ?? 'unknown');
    }
    // ...
}
```

**修复**：添加了专用的类型安全提取函数，能够处理字符串和对象两种格式。

```typescript
// 修复代码 - 新增 extractRawToolName 函数
function extractRawToolName(part: ToolUIPart | DynamicToolUIPart): string {
    if (part.type === 'dynamic-tool') {
        const rawToolName = part.toolName;
        if (typeof rawToolName === 'string') {
            return rawToolName || 'dynamic-tool';
        }
        // Handle case where toolName is an object with id/name
        if (rawToolName && typeof rawToolName === 'object') {
            const obj = rawToolName as Record<string, unknown>;
            if (typeof obj.name === 'string') return obj.name;
            if (typeof obj.id === 'string') return obj.id;
        }
        return 'dynamic-tool';
    }
    return part.type.replace(/^tool-/, '');
}

// 修复代码 - formatToolNameWithRelativePath 增强
function formatToolNameWithRelativePath(toolName: unknown): string {
    if (typeof toolName !== 'string') {
        // Handle case where toolName is an object with id/name (some providers return this)
        if (toolName && typeof toolName === 'object') {
            const obj = toolName as Record<string, unknown>;
            if (typeof obj.name === 'string') return obj.name;
            if (typeof obj.id === 'string') return obj.id;
        }
        return String(toolName ?? 'unknown');
    }
    // Pattern: tool action followed by an absolute path
    // ...
}
```

### 问题 2: 缺乏消息快照和回滚机制

**文件**: `electron/main.ts`, `electron/preload.ts`, `electron/server.ts`

**问题**：系统缺乏消息级别的快照机制，用户无法回滚到特定消息状态，也无法撤销文件修改操作。

```typescript
// 问题：缺少快照服务 IPC 处理
// 原有代码中没有任何快照相关的处理逻辑
```

**修复**：实现了完整的快照服务 API 和消息回滚功能。

```typescript
// 修复代码 - 添加快照服务 IPC 处理
ipcMain.handle('snapshot-create', async (_, workspaceRoot: string, message: string): Promise<Snapshot> => {
    const service = getSnapshotService(workspaceRoot);
    return service.createSnapshot(message);
});

ipcMain.handle('snapshot-rollback', async (_, workspaceRoot: string, snapshotId: string, createBackup?: boolean): Promise<RollbackResult> => {
    const service = getSnapshotService(workspaceRoot);
    return service.rollbackToSnapshot(snapshotId, createBackup ?? true);
});

// 修复代码 - 消息回滚 API
private async rollbackToMessage(req: express.Request, res: express.Response) {
    const { messageId } = req.params;
    const { mode } = req.body as { mode: 'files-only' | 'files-and-messages' };
    
    const message = databaseService.getMessageById(messageId);
    const snapshotId = message.metadata?.snapshotId;
    
    if (!snapshotId) {
        return res.status(400).json({ error: 'No snapshot associated with this message. Cannot rollback.' });
    }
    
    // Rollback files to the snapshot
    const snapshotService = getSnapshotService(workspacePath);
    const rollbackResult = await snapshotService.rollbackToSnapshot(snapshotId, true);
    // ...
}
```

### 问题 3: 数据库模式缺少快照关联

**文件**: `electron/database-schema.ts`

**问题**：消息元数据结构中缺少快照 ID 字段，无法关联消息与文件状态快照。

```typescript
// 问题代码 - 缺少快照关联
export interface ChatMessageMetadata {
    reasoningDuration?: number;
    usage?: ChatMessageUsageMetadata;
    // 缺少 snapshotId 字段
}
```

**修复**：在消息元数据中添加快照 ID 字段。

```typescript
// 修复代码
export interface ChatMessageMetadata {
    reasoningDuration?: number;
    usage?: ChatMessageUsageMetadata;
    // Snapshot ID for file rollback - created before assistant message generation
    snapshotId?: string;
    // Versioning/UI metadata (computed when reading)
    slotId?: string;
    depth?: number;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `297e6a5` | 修复工具名称对象格式解析，添加类型安全检查 |
| `29f67ac` | 实现消息快照回滚功能，支持文件状态恢复 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **工具调用失败** | 中 | 使用特定提供商的动态工具时显示异常 |
| **类型错误崩溃** | 中 | 工具名称解析失败导致界面渲染问题 |
| **功能缺失** | 中 | 无法回滚消息和文件修改操作 |
| **工作流中断** | 低 | 用户需手动处理工具调用错误 |

## 经验教训

### 1. 多提供商环境下的数据格式标准化

不同 AI 提供商可能返回不同格式的数据结构，即使是同一概念（如工具名称）也可能有字符串、对象等多种表示形式。系统设计时必须考虑这种差异性。

**行动项**: 建立提供商数据格式适配层，统一处理不同格式的输入。

### 2. 类型安全的防护性编程

在 TypeScript 中，即使有类型定义，运行时数据仍可能与预期类型不符。需要在关键数据处理点添加运行时类型检查。

**行动项**: 引入运行时类型验证库（如 zod），对外部数据进行严格验证。

### 3. 核心功能的渐进式实现

用户工作流中的核心功能（如撤销/回滚）应该在系统设计初期就考虑，而不是后续补充。这样可以避免架构不兼容问题。

**行动项**: 制定功能优先级矩阵，确保核心用户流程功能的完整性。

## 预防措施

### 短期

- [ ] 审查所有动态数据处理点，添加类型安全检查
- [ ] 为所有提供商接口建立数据格式验证规范
- [ ] 添加工具调用的集成测试覆盖多种数据格式

### 长期

- [ ] 实现提供商数据适配层，统一处理格式差异
- [ ] 建立运行时类型验证机制
- [ ] 设计更完善的撤销/重做系统架构
- [ ] 添加 E2E 测试覆盖多提供商场景

## 相关文档

- `src/components/ChatMessageCard.tsx` - 主要的工具调用显示组件
- `src/components/ThreadSearchModal.tsx` - 搜索模态框中的工具预览
- `electron/database-schema.ts` - 数据库模式定义，添加快照字段
- `electron/main.ts` - 主进程 IPC 处理，新增快照服务
- `electron/preload.ts` - 渲染进程 API 接口定义
- `electron/server.ts` - HTTP API 服务器，消息回滚端点
- `electron/snapshotService.ts` - 快照服务实现
- `src/pages/Chat.tsx` - 聊天页面主组件
- `src/services/chatApiClient.ts` - 聊天 API 客户端
- `src/types/chat.ts` - 聊天相关类型定义