# Postmortem: 任务执行生命周期管理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-099 |
| **严重级别** | P1 - 高 (功能性阻塞和用户体验问题) |
| **影响范围** | 所有使用任务管理功能的用户，Claude Code 工具用户 |
| **发生时间** | 2026-03-08 17:44 ~ 2026-03-08 19:39 |
| **持续时间** | 约 2 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

系统的任务执行生命周期管理存在多个严重问题：

1. **任务创建被完全阻塞**：由于活跃任务数量始终达到上限，Alma 无法创建新任务，用户的任务请求被静默拒绝
2. **任务生命周期管理缺失**：已完成或失败的任务永远不会被清理，导致系统中堆积大量"僵尸"任务
3. **任务执行状态不明确**：任务可能无声地死亡或卡在中间状态，没有明确的推进或取消机制
4. **工具依赖问题**：acpx (Claude Code CLI) 需要全局安装，对用户造成环境配置负担

这些问题导致用户无法正常使用任务管理功能，严重影响了系统的核心功能体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 17:44 | **第一轮修复**：任务自动清理 + acpx 依赖捆绑 | `e2cbf1a5` |
| 03-08 19:39 | **架构重构**：任务生命周期管理优化 | `b88318f9` |

## 根因分析

### 核心问题：缺乏有效的任务生命周期管理机制

系统设计了任务创建的限制机制，但没有相应的清理和状态管理机制，导致任务只能"进入"不能"退出"。

### 问题 1: 任务创建被硬限制阻塞

**文件**: `electron/services/autoMissionService.ts`

**问题**：简单的任务数量限制没有考虑任务清理，导致一旦达到上限就永远无法创建新任务。

```typescript
// 问题代码
const existing = readMissions();
const activeMissions = existing.filter(m => m.status === 'active' || m.status === 'pending');
if (activeMissions.length >= 5) {
    return { created: false, reason: 'Too many active missions already' };
}
```

**修复**：在检查限制前先执行自动清理，移除过期的无进度任务。

```typescript
// 修复代码
// Auto-cleanup stale missions before checking limit
const existing = readMissions();
const activeMissions = existing.filter(m => m.status === 'active' || m.status === 'pending');
const now = Date.now();
const STALE_THRESHOLD_MS = 24 * 60 * 60 * 1000; // 24 hours
let cleaned = 0;
for (const m of activeMissions) {
    const updatedAt = new Date(m.updatedAt).getTime();
    const isStale = now - updatedAt > STALE_THRESHOLD_MS;
    const hasProgress = m.goals.some((g: MissionGoal) => g.status === 'done' || g.status === 'in-progress');
    // Cancel missions that are stale AND have no progress at all
    if (isStale && !hasProgress) {
        m.status = 'cancelled';
        m.updatedAt = new Date().toISOString();
        m.summary = 'Auto-cancelled: no progress for 24+ hours';
        cleaned++;
    }
}
```

### 问题 2: 缺乏任务卡死检测和处理机制

**文件**: `electron/services/missionExecutorService.ts`

**问题**：任务执行器只负责启动和调度，没有检测和处理卡死状态的逻辑。

```typescript
// 原有代码缺少 Step 5 - 处理卡死任务的逻辑
// 任务可能无声地停在 pending 或 blocked 状态
```

**修复**：添加卡死任务检测，根据不同情况采取相应行动。

```typescript
// 修复代码
// Step 5: Handle stuck missions — no running agents, no pending goals available, mission still active
for (const m of missions) {
    if (m.status !== 'active') continue;
    const mRunning = getRunningAgentCount(m);
    if (mRunning > 0) continue; // agents are working, not stuck

    const pendingGoals = m.goals.filter(g => g.status === 'pending');
    const blockedGoals = m.goals.filter(g => g.status === 'blocked');
    const inProgressGoals = m.goals.filter(g => g.status === 'in-progress' || g.status === 'active');

    // No running agents and no in-progress goals — mission is stuck
    if (inProgressGoals.length === 0) {
        if (pendingGoals.length === 0 && blockedGoals.length > 0) {
            // All remaining goals are blocked → auto-cancel with summary notification
            m.status = 'cancelled';
            m.summary = `Cancelled: ${blockedGoals.length} goal(s) blocked, ${doneGoals.length}/${m.goals.length} completed`;
        } else if (pendingGoals.length > 0 && !getNextPendingGoal(m)) {
            // Reset attempt counts and try again — don't give up silently
            for (const g of pendingGoals) {
                goalRetries.delete(`${m.id}:${g.id}`);
            }
        }
    }
}
```

### 问题 3: acpx 工具依赖配置复杂

**文件**: `electron/tools/agentExecutor.ts`, `package.json`

**问题**：acpx 需要用户手动全局安装，增加了使用门槛。

```typescript
// 问题代码 - 只检查全局路径
const candidates = [
    path.join(os.homedir(), '.local/share/mise/installs/node/22.22.0/bin/acpx'),
    path.join(os.homedir(), '.local/bin/acpx'),
    '/usr/local/bin/acpx',
];
```

**修复**：将 acpx 作为依赖打包，优先使用本地版本。

```typescript
// 修复代码
const candidates = [
    // Bundled with Alma (always available)
    path.join(__dirname, '..', 'node_modules', '.bin', 'acpx'),
    path.join(__dirname, '..', '..', 'node_modules', '.bin', 'acpx'),
    // Global installs
    path.join(os.homedir(), '.local/share/mise/installs/node/22.22.0/bin/acpx'),
    path.join(os.homedir(), '.local/bin/acpx'),
    '/usr/local/bin/acpx',
    '/opt/homebrew/bin/acpx',
];
```

### 问题 4: 任务管理概念模型混淆

**文件**: `electron/server.ts`

**问题**：系统提示中使用"任务卫生"概念，暗示任务会"腐败"，这是错误的心智模型。

```typescript
// 问题代码 - 错误的心智模型
**MISSION HYGIENE**: Periodically review active missions with \`alma mission list\`. If a mission has been stuck for 24+ hours with no progress, CANCEL it: \`alma mission cancel <id> --reason "stale"\`. Don't let dead missions block new ones.
```

**修复**：改为"任务健康"概念，专注于状态检查和问题解决。

```typescript
// 修复代码 - 正确的心智模型
**MISSION HEALTH**: During heartbeat, run \`alma mission list\` to check mission status. If a mission has blocked goals, investigate the errors and either fix the root cause or cancel the mission with a clear reason. Never leave a mission stuck — either push it forward or make a decision about it.
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e2cbf1a5` | 添加 24 小时任务自动清理机制，捆绑 acpx 依赖 |
| `b88318f9` | **架构重构**：移除"过期任务"概念，建立主动状态管理 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全阻塞** | 严重 | 无法创建新任务，任务管理功能失效 |
| **任务状态不明** | 高 | 任务可能卡死，用户不知道执行状态 |
| **环境配置复杂** | 中 | 需要手动安装 acpx 才能使用 Claude Code |
| **系统资源浪费** | 中 | 僵尸任务占用内存和存储空间 |

## 经验教训

### 1. 生命周期管理必须完整设计

任何有状态的系统组件都必须设计完整的生命周期：创建、执行、监控、清理。只设计"入口"没有"出口"会导致资源泄漏和功能阻塞。

**行动项**: 为所有有状态的功能建立完整的生命周期管理检查清单。

### 2. 限制机制需要配套的释放机制

当系统实施资源限制时（如最大活跃任务数），必须同时提供资源释放机制，否则限制会变成永久阻塞。

**行动项**: 审查所有资源限制逻辑，确保有对应的清理和释放机制。

### 3. 状态检测比被动清理更重要

相比于定时清理"过期"资源，主动检测和处理异常状态更有效。系统应该能够识别卡死状态并采取行动。

**行动项**: 建立系统健康检查机制，定期扫描异常状态。

### 4. 依赖管理应该对用户透明

核心功能的依赖应该内置，不应该要求用户进行复杂的环境配置。

**行动项**: 审查所有外部依赖，将核心功能相关的依赖内置到应用中。

## 预防措施

### 短期

- [ ] 添加任务生命周期的集成测试覆盖
- [ ] 建立任务状态异常的监控和告警
- [ ] 审查所有资源限制逻辑的清理机制

### 长期

- [ ] 设计统一的系统资源生命周期管理框架
- [ ] 实现任务执行状态的实时仪表盘
- [ ] 建立自动化的系统健康检查机制
- [ ] 重构依赖管理，减少用户环境配置要求

## 架构建议

### 推荐的任务生命周期管理模式

```
任务创建
    │
    ├─ 状态检查 (资源限制 + 自动清理)
    │
    ├─ 任务执行
    │       │
    │       ├─ 定期健康检查
    │       │       │
    │       │       ├─ 进度检测
    │       │       ├─ 卡死识别
    │       │       └─ 自动干预 (重试/取消)
    │       │
    │       └─ 状态转换 (pending → active → done/cancelled)
    │
    └─ 自动清理 (完成/取消后)
```

## 相关文档

- `electron/services/autoMissionService.ts` - 任务自动创建和清理逻辑
- `electron/services/missionExecutorService.ts` - 任务执行和状态管理
- `electron/tools/agentExecutor.ts` - acpx 工具路径解析
- `electron/server.ts` - 系统提示和指导
- `package.json` - 依赖管理配置