# Postmortem: 系统启动恢复机制

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-096 |
| **严重级别** | P1 - 高 (任务恢复机制故障) |
| **影响范围** | 所有在应用重启后需要恢复中断任务的用户 |
| **发生时间** | 2026-03-08 01:40:35 ~ 2026-03-08 01:45:36 |
| **持续时间** | 约 5 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

系统启动时的任务恢复机制存在严重缺陷，导致用户在应用崩溃或强制退出后无法正确恢复中断的长期运行任务（如 Claude Code 和子代理任务）。主要问题包括：

1. **恢复检测范围过宽**：工具状态清理扫描所有历史消息，将 116 个历史线程标记为中断状态
2. **执行顺序错误**：重置卡住的生成任务在清理过期工具状态之前执行，导致无法正确检测中断标记
3. **重启后检测失败**：多次重启后丢失中断任务检测能力，因为系统只检查 `isGenerating=true` 的线程，而该标志在首次重启时已被重置

这导致用户需要手动重新启动被中断的长期任务，严重影响工作流程的连续性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 01:40 | 修复重启检测逻辑，扩大搜索范围 | `012587bd` |
| 03-08 01:45 | 修复执行顺序和清理范围 | `24205fb7` |

## 根因分析

### 问题 1: 工具状态清理范围过于宽泛

**文件**: `electron/server.ts`

**问题**：`cleanupStaleToolStates` 方法扫描所有历史消息，将大量历史任务标记为中断状态，造成系统资源浪费和错误的中断标记。

```typescript
// 问题代码
const rows = sqlite
    .prepare(
        `SELECT id, message FROM chat_messages
         WHERE message LIKE '%"state":"input-available"%'
            OR message LIKE '%"state":"input-streaming"%'
         ORDER BY created_at DESC LIMIT 100`
    )
    .all() as Array<{ id: string; message: string }>;
```

**修复**：添加时间范围限制，只处理最近 30 分钟内的消息。

```typescript
// 修复代码
const cutoffTime = new Date(Date.now() - 30 * 60 * 1000).toISOString();
const rows = sqlite
    .prepare(
        `SELECT id, message FROM chat_messages
         WHERE (message LIKE '%"state":"input-available"%'
            OR message LIKE '%"state":"input-streaming"%')
            AND created_at > ?
         ORDER BY created_at DESC LIMIT 100`
    )
    .all(cutoffTime) as Array<{ id: string; message: string }>;
```

### 问题 2: 启动恢复执行顺序错误

**文件**: `electron/server.ts`

**问题**：`resetStuckGenerations` 在 `cleanupStaleToolStates` 之前执行，导致无法检测到被标记为"Interrupted (app restarted)"的工具状态。

```typescript
// 问题代码 - 在 initializeServer 中
logServer('Checking for stuck generations...');
this.resetStuckGenerations();
logServer('Stuck generations check complete');
// ... 后续在 server listen 回调中才执行 cleanupStaleToolStates
```

**修复**：调整执行顺序，确保清理在检测之前完成。

```typescript
// 修复代码
// Note: resetStuckGenerations is called AFTER cleanupStaleToolStates (in server listen callback)
// to properly detect "Interrupted (app restarted)" tool states
logServer('Startup recovery will run after server is ready');

// 在 server listen 回调中的正确顺序
this.cleanupStaleToolStates();

// Startup recovery: detect interrupted tasks and resume them  
// Must run AFTER cleanupStaleToolStates so we can detect "Interrupted (app restarted)" markers
this.resetStuckGenerations();
```

### 问题 3: 多次重启后检测机制失效

**文件**: `electron/server.ts`

**问题**：检测逻辑只检查 `isGenerating=true` 的线程，但该标志在首次重启时已被重置，导致后续重启无法检测到中断的任务。

```typescript
// 问题代码
const stuckThreads = databaseService.getThreads().filter(thread => thread.isGenerating);
for (const thread of stuckThreads) {
    databaseService.updateThread(thread.id, { isGenerating: false });
    resetCount++;
    
    // 只有在 isGenerating=true 的线程中才检查工具状态
    const messages = databaseService.getMessagesByThreadId(thread.id);
    // ...
}
```

**修复**：扩展检测范围到所有最近更新的线程，检查包含中断标记的工具部分。

```typescript
// 修复代码
const allThreads = databaseService.getThreads();
for (const thread of allThreads) {
    // 重置卡住的生成状态
    if (thread.isGenerating) {
        databaseService.updateThread(thread.id, { isGenerating: false });
        resetCount++;
    }
    
    // 检查所有最近更新的线程是否有中断的工具调用
    const recentCutoff = Date.now() - 30 * 60 * 1000;
    const threadUpdatedAt = thread.updatedAt ? new Date(thread.updatedAt).getTime() : 0;
    if (threadUpdatedAt < recentCutoff) continue;
    
    const hadInterruptedTool = msg.parts?.some(
        (p: Record<string, unknown>) =>
            typeof p.type === 'string' &&
            (p.type.startsWith('tool-') || p.type === 'dynamic-tool') &&
            (p.state === 'input-available' ||
                p.state === 'input-streaming' ||
                (p.state === 'output-error' && p.errorText === 'Interrupted (app restarted)'))
    );
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `012587bd` | 修复重启检测逻辑，扩大搜索范围到所有最近更新的线程 |
| `24205fb7` | 修复执行顺序和清理范围，限制到最近 30 分钟 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **任务丢失** | 高 | 中断的长期任务无法自动恢复 |
| **工作流中断** | 高 | 用户需要手动重新启动被中断的任务 |
| **资源浪费** | 中 | 系统扫描大量历史数据，影响启动性能 |
| **状态不一致** | 中 | 116 个历史线程被错误标记为中断状态 |

## 经验教训

### 1. 时间范围限制的重要性

在处理历史数据清理时，必须设定合理的时间范围限制，避免对大量无关历史数据进行不必要的处理。

**行动项**: 为所有数据清理操作添加时间范围限制，建立清理操作的最佳实践文档。

### 2. 启动时操作的依赖顺序管理

系统启动时的多个初始化操作之间存在依赖关系，必须确保正确的执行顺序，特别是数据清理和状态检测之间的先后关系。

**行动项**: 建立启动时操作的依赖图，使用依赖管理模式确保执行顺序。

### 3. 状态恢复机制的健壮性设计

恢复机制不应依赖于易变的状态标志，而应基于数据的实际内容进行判断，确保在多次重启场景下仍能正确工作。

**行动项**: 重构恢复机制，基于消息内容而非线程状态进行判断。

## 预防措施

### 短期

- [ ] 为所有启动时的数据处理操作添加时间范围限制
- [ ] 添加启动恢复机制的集成测试，覆盖多次重启场景
- [ ] 增强启动时的日志输出，便于问题诊断

### 长期

- [ ] 实现基于依赖关系的启动初始化管理器
- [ ] 设计更健壮的任务状态持久化机制
- [ ] 建立启动时性能监控，防止历史数据扫描影响用户体验

## 相关文档

- `electron/server.ts` - 主要修复文件，包含启动恢复逻辑