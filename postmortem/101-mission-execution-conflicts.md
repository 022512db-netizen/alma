# Postmortem: 任务执行重复和冲突问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-101 |
| **严重级别** | P1 - 高优先级 (功能逻辑错误) |
| **影响范围** | 所有使用任务执行功能的用户 |
| **发生时间** | 2026-03-10 ~ 2026-03-10 |
| **持续时间** | 约 12 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

任务执行系统存在多个严重的重复执行和状态冲突问题：

1. **任务卡片重复显示**：每次任务进度更新都会生成新的任务卡片，导致同一个任务显示多个进度卡片
2. **AI重复执行任务**：当系统自动创建任务时，聊天 AI 也会同时执行相同的工作，造成资源浪费和结果冲突
3. **重试按钮无效**：任务目标重试按钮无法正常工作，因为旧的代理条目阻止了重新执行

这些问题导致用户界面混乱、资源重复消耗，严重影响了任务执行功能的可用性和用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-10 05:38 | 修复重试按钮无效问题 | `d8b2f9b6` |
| 03-10 17:34 | 修复 AI 重复执行任务 | `26bdd24c` |
| 03-10 17:43 | 修复重复任务卡片显示 | `156318f7` |

## 根因分析

### 问题 1: 任务卡片重复显示

**文件**: `electron/services/missionExecutorService.ts`

**问题**：`notifyThread` 函数在每次任务进度更新时都会添加 `<!-- mission:ID -->` 标记，导致前端渲染多个 `MissionProgressCard` 组件。

```typescript
// 问题代码
function notifyThread(threadId: string | undefined, text: string, missionId?: string): void {
    if (!threadId || !threadNotifier) return;
    try {
        // Include mission marker so the chat UI renders an interactive card
        const markedText = missionId ? `<!-- mission:${missionId} -->\n${text}` : text;
        const uiMessage: UIMessage = {
            id: `mission-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
            role: 'assistant',
            parts: [
                {
                    type: 'text',
                    text: markedText,
                },
            ],
            createdAt: new Date(),
        };
        threadNotifier(uiMessage);
    } catch (error) {
        console.error('[MissionExecutor] Failed to notify thread:', error);
    }
}

// 调用时传入 missionId
notifyThread(
    mission.threadId,
    `📋 **Mission Progress** — ${mission.description}\n\n✅ Goal #${goal.id} completed (Alma takeover): ${goal.text}\n📊 Progress: ${done}/${mission.goals.length} goals done`,
    mission.id
);
```

**修复**：移除进度更新消息中的任务标记，只在初始创建时显示交互式卡片。

```typescript
// 修复代码
/**
 * NOTE: Progress messages are plain text — no <!-- mission:ID --> marker.
 * The interactive MissionProgressCard is only rendered for the initial creation
 * message (injected by server.ts). This prevents duplicate cards per mission.
 */
function notifyThread(threadId: string | undefined, text: string): void {
    if (!threadId || !threadNotifier) return;
    try {
        const uiMessage: UIMessage = {
            id: `mission-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
            role: 'assistant',
            parts: [
                {
                    type: 'text',
                    text,
                },
            ],
            createdAt: new Date(),
        };
        threadNotifier(uiMessage);
    } catch (error) {
        console.error('[MissionExecutor] Failed to notify thread:', error);
    }
}

// 调用时不传入 missionId
notifyThread(
    mission.threadId,
    `📋 **Mission Progress** — ${mission.description}\n\n✅ Goal #${goal.id} completed (Alma takeover): ${goal.text}\n📊 Progress: ${done}/${mission.goals.length} goals done`
);
```

### 问题 2: AI 重复执行任务

**文件**: `electron/server.ts`

**问题**：任务自动创建是异步执行的（fire-and-forget），聊天 AI 在任务创建的同时也开始执行相同的工作，导致重复执行。

```typescript
// 问题代码
// Auto-mission creation: fire-and-forget analysis of user message
maybeCreateMission(userText, threadId, contextMsgs, missionSource)
    .then(result => {
        if (result.created && result.mission) {
            console.log(`[AutoMission] Created mission ${result.mission.id} for thread ${threadId}: "${result.mission.description}"`);
            // ... 后续处理
        }
    })
    .catch(err => {
        console.error('[AutoMission] Background creation failed:', err);
    });
```

**修复**：等待任务创建完成，如果创建了任务，则在系统提示中注入关键指令阻止 AI 执行任务。

```typescript
// 修复代码
// Track auto-created mission so we can inject context into the system prompt
let autoCreatedMission: { id: string; description: string; goals: Array<{ id: number; text: string }> } | null = null;

// Auto-mission creation: await analysis so we can prevent the chat AI
// from also working on the task (mission executor will handle it).
try {
    const missionResult = await maybeCreateMission(userText, threadId, contextMsgs, missionSource);
    if (missionResult.created && missionResult.mission) {
        const m = missionResult.mission;
        console.log(`[AutoMission] Created mission ${m.id} for thread ${threadId}: "${m.description}"`);
        // Store for system prompt injection later
        autoCreatedMission = m;
        // ... 注入任务卡片
    } else {
        autoCreatedMission = null;
    }
} catch (err) {
    console.error('[AutoMission] Mission creation failed:', err);
    autoCreatedMission = null;
}

// 在系统提示中注入任务上下文
if (autoCreatedMission) {
    const missionContext = `
MISSION AUTO-CREATED (CRITICAL — READ CAREFULLY):
A mission has been automatically created for this task. The Mission Executor will spawn background agents to work on each goal.

⚠️ You MUST NOT start working on these goals yourself. Do NOT write code, create files, run commands, or use tools to execute the task.
Instead, briefly acknowledge that a mission has been created and the goals will be handled by background agents.`;
    systemPrompt = `${systemPrompt}${missionContext}`;
}
```

### 问题 3: 重试按钮无效

**文件**: `electron/services/missionExecutorService.ts`

**问题**：`retryMissionGoal` 函数只清除了重试计数器，但 `getNextPendingGoal` 函数通过计算 `mission.agents` 条目数量来判断重试次数，旧的代理条目会导致目标立即被重新阻塞。

```typescript
// 问题代码
export function retryMissionGoal(missionId: string, goalId: string | number): { success: boolean; error?: string } {
    // ... 验证逻辑
    
    // Clear retry counter so the executor will pick it up
    goalRetries.delete(`${missionId}:${goalId}`);
    
    // 缺少清理旧代理条目的逻辑
    logMission(mission, `Goal #${goalId} manually retried by user`, 'goal-retry');
    mission.updatedAt = new Date().toISOString();
    
    return { success: true };
}
```

**修复**：在重试时移除该目标的所有旧代理条目，确保重新开始计数。

```typescript
// 修复代码
export function retryMissionGoal(missionId: string, goalId: string | number): { success: boolean; error?: string } {
    // ... 验证逻辑
    
    // Clear retry counter so the executor will pick it up
    goalRetries.delete(`${missionId}:${goalId}`);

    // Remove old agent entries for this goal so getNextPendingGoal won't
    // count them toward the attempt limit and immediately re-block
    mission.agents = mission.agents.filter(a => String(a.goalId) !== String(goalId));

    logMission(mission, `Goal #${goalId} manually retried by user`, 'goal-retry');
    mission.updatedAt = new Date().toISOString();

    return { success: true };
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d8b2f9b6` | 修复重试按钮无效 - 移除阻塞重新执行的旧代理条目 |
| `26bdd24c` | 修复聊天 AI 重复执行任务工作 |
| `156318f7` | 修复重复任务卡片 - 每个任务只显示一个卡片 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **UI 混乱** | 高 | 同一任务显示多个进度卡片，界面杂乱 |
| **资源浪费** | 高 | AI 和任务执行器同时执行相同工作 |
| **功能失效** | 中 | 任务目标重试按钮无法正常工作 |
| **结果冲突** | 中 | 重复执行可能导致不一致的结果 |
| **用户困惑** | 中 | 不清楚哪个是真实的任务进度 |

## 经验教训

### 1. 异步操作的协调性

在有多个系统同时处理相同数据时，必须确保它们之间的协调。使用 fire-and-forget 模式会导致竞态条件和重复执行问题。

**行动项**: 建立异步操作协调机制，确保关键决策点是同步的。

### 2. UI 标记语义的一致性

UI 标记（如 `<!-- mission:ID -->`）应该有明确的语义定义，避免在不应该触发 UI 组件的地方误用。

**行动项**: 制定 UI 标记使用规范，明确各种标记的使用场景。

### 3. 状态清理的完整性

在重置功能时，必须清理所有相关的状态数据，而不仅仅是表面的标志位。

**行动项**: 建立状态清理检查清单，确保重置操作的完整性。

## 预防措施

### 短期

- [ ] 添加任务执行重复检测机制
- [ ] 为任务系统添加集成测试，覆盖重试和重复执行场景
- [ ] 审查所有使用 UI 标记的地方，确保语义正确

### 长期

- [ ] 重构任务协调机制，使用中心化的任务调度器
- [ ] 实现任务执行锁机制，防止重复执行
- [ ] 建立任务系统的端到端监控

## 架构建议

### 推荐的任务协调模式

```
用户请求
    │
    ├─ 任务分析器 (判断是否需要创建任务)
    │       │
    │       ├─ 创建任务 → 阻止 AI 执行
    │       └─ 不创建任务 → AI 正常处理
    │
    └─ 统一调度器确保互斥
```

## 相关文档

- `electron/services/missionExecutorService.ts` - 任务执行服务主逻辑
- `electron/server.ts` - 服务器主文件，处理任务自动创建
- 任务系统的 WebSocket 消息处理
- 任务进度 UI 组件渲染逻辑