# Postmortem: 智能体日志持久化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-093 |
| **严重级别** | P2 - 中等 (数据持久化缺陷) |
| **影响范围** | 所有使用智能体任务功能的用户 |
| **发生时间** | 2026-03-08 03:28 ~ 2026-03-08 03:32 |
| **持续时间** | 约 4 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

智能体任务执行日志存在严重的持久化问题，导致用户在应用重启、热重载或进程崩溃后丢失所有智能体对话历史。系统原本将智能体消息存储在内存中，没有有效的持久化机制，在非正常关闭情况下会造成数据丢失。此外，API 返回的消息数据不完整，当数据库中没有相应消息时，用户无法看到任何智能体执行记录，严重影响用户体验和调试能力。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 03:28 | 修复 API 返回内存消息数据 | `8da08b95` |
| 03-08 03:30 | **主要修复**：实现 JSONL 文件持久化 | `1c2e2f7b` |
| 03-08 03:32 | 完善三层回退机制 | `2f72ac94` |

## 根因分析

### 问题 1: API 仅返回数据库消息，忽略内存数据

**文件**: `electron/server.ts`

**问题**：智能体任务详情 API 仅从数据库获取消息，当 acpx 模式不写入数据库时，用户看不到任何智能体执行记录。

```typescript
// 问题代码
res.json({
    task: {
        id: task.id,
        title: task.title,
        description: task.description,
        status: task.status,
        threadId: task.threadId,
        createdAt: task.createdAt,
        updatedAt: task.updatedAt,
    },
    messages, // 只返回数据库中的消息，忽略内存中的任务消息
});
```

**修复**：合并数据库消息与内存任务消息，优先使用数据库消息。

```typescript
// 修复代码
// Merge DB messages with in-memory task messages (from appendTaskMessage)
const taskMessages = (task.messages ?? []).map(m => ({
    role: m.role,
    content: m.content?.substring(0, 2000) ?? '',
    createdAt: m.timestamp,
}));
// Use task messages if DB messages are empty (acpx mode doesn't write to DB)
const allMessages = messages.length > 0 ? messages : taskMessages;

res.json({
    task: {
        // task metadata
    },
    messages: allMessages, // 返回合并后的消息
});
```

### 问题 2: 智能体消息仅存储在内存中，重启后丢失

**文件**: `electron/tools/taskManager.ts`

**问题**：`appendTaskMessage` 函数只将消息保存到内存数组中，仅在每 5 条消息时调用 `persistTasks()` 批量写入，但不包含消息内容。

```typescript
// 问题代码
export function appendTaskMessage(taskId: string, role: string, content: string): void {
    const existing = tasks.get(taskId);
    if (!existing) return;
    if (!existing.messages) existing.messages = [];
    existing.messages.push({ role, content, timestamp: new Date().toISOString() });
    existing.updatedAt = new Date().toISOString();
    // Persist, but throttle — don't write on every single chunk
    if (existing.messages.length % 5 === 0 || role === 'system') {
        persistTasks(); // 只保存任务元数据，不保存消息内容
    }
}
```

**修复**：每条消息立即写入独立的 JSONL 文件，确保数据不丢失。

```typescript
// 修复代码
const TASK_LOGS_DIR = join(TASKS_DIR, 'logs');

export function appendTaskMessage(taskId: string, role: string, content: string): void {
    const existing = tasks.get(taskId);
    if (!existing) return;
    if (!existing.messages) existing.messages = [];
    const entry = { role, content, timestamp: new Date().toISOString() };
    existing.messages.push(entry);
    existing.updatedAt = new Date().toISOString();

    // Append to per-task JSONL file on disk (survives restarts)
    try {
        if (!existsSync(TASK_LOGS_DIR)) mkdirSync(TASK_LOGS_DIR, { recursive: true });
        appendFileSync(join(TASK_LOGS_DIR, `${taskId}.jsonl`), JSON.stringify(entry) + '\n');
    } catch (err) {
        console.error(`[TaskManager] Failed to append log for ${taskId}:`, err);
    }
}
```

### 问题 3: 缺少读取磁盘日志的功能

**文件**: `electron/tools/taskManager.ts`

**问题**：系统没有从磁盘读取持久化日志的功能，重启后无法恢复历史消息。

```typescript
// 修复代码 - 新增功能
/** Read persisted log entries for a task from disk. */
export function getTaskMessages(taskId: string): Array<{ role: string; content: string; timestamp: string }> {
    const logFile = join(TASK_LOGS_DIR, `${taskId}.jsonl`);
    if (!existsSync(logFile)) return [];
    try {
        return readFileSync(logFile, 'utf-8')
            .split('\n')
            .filter(Boolean)
            .map(line => JSON.parse(line));
    } catch {
        return [];
    }
}
```

### 问题 4: 缺少完整的回退机制

**文件**: `electron/server.ts`

**问题**：API 只实现了数据库到磁盘文件的二级回退，没有考虑到旧版本智能体仍有内存消息的情况。

```typescript
// 问题代码
// Use DB messages if available, otherwise disk logs
const allMessages = messages.length > 0 ? messages : diskMessages;
```

**修复**：实现三层完整回退：数据库 → 磁盘 JSONL → 内存消息。

```typescript
// 修复代码
// Fallback chain: DB messages → disk JSONL → in-memory task.messages
const memMessages = (task.messages ?? []).map(m => ({
    role: m.role,
    content: m.content?.substring(0, 2000) ?? '',
    createdAt: m.timestamp,
}));
const allMessages = messages.length > 0 ? messages : diskMessages.length > 0 ? diskMessages : memMessages;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8da08b95` | 修复 API 返回内存消息并清理未使用导入 |
| `1c2e2f7b` | **主要修复**：实现基于 JSONL 的磁盘持久化 |
| `2f72ac94` | 实现完整的三层数据回退机制 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据丢失** | 高 | 应用重启后智能体对话历史完全丢失 |
| **调试困难** | 中 | 无法追溯智能体执行过程和错误记录 |
| **用户体验** | 中 | acpx 模式下看不到智能体响应内容 |
| **开发效率** | 中 | 热重载导致开发过程中测试数据丢失 |

## 经验教训

### 1. 关键数据必须立即持久化

对于用户生成的重要数据，不应该依赖批量写入或内存缓存。每条智能体消息都代表用户的交互成果，必须在生成时立即保存到磁盘。

**行动项**: 审查所有用户数据存储点，确保关键数据立即持久化。

### 2. 实现多层数据回退机制

系统应该考虑不同版本、不同模式下的数据兼容性，提供完整的回退链条确保用户数据不丢失。

**行动项**: 建立数据迁移和兼容性测试流程。

### 3. 使用合适的文件格式存储日志

JSONL (JSON Lines) 格式非常适合追加式日志记录，每行一个 JSON 对象，支持流式读写，即使文件损坏也只影响部分数据。

**行动项**: 制定日志文件格式规范，统一使用 JSONL 格式。

## 预防措施

### 短期

- [ ] 添加智能体任务持久化的集成测试
- [ ] 审查所有临时存储在内存中的用户数据
- [ ] 添加磁盘空间不足时的错误处理

### 长期

- [ ] 实现统一的数据持久化层，避免各模块独立实现
- [ ] 建立数据备份和恢复机制
- [ ] 添加数据完整性校验和自动修复功能
- [ ] 实现日志文件的自动清理和归档机制

## 相关文档

- `electron/server.ts` - API 端点和数据回退逻辑
- `electron/tools/taskManager.ts` - 任务管理和日志持久化核心逻辑