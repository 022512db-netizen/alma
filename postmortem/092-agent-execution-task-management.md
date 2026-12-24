# Postmortem: 智能体执行和任务管理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-092 |
| **严重级别** | P1 - 高严重 (核心功能故障) |
| **影响范围** | 所有使用智能体自动执行任务的用户 |
| **发生时间** | 2026-03-08 02:12 ~ 2026-03-08 03:57 |
| **持续时间** | 约 1 小时 45 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

智能体执行系统出现多个严重问题，导致任务执行完全失效：

1. **重复执行问题**：多个智能体同时处理同一个目标，造成资源浪费和冲突
2. **孤儿进程问题**：应用重启后，原有任务丢失但目标状态未重置，导致任务永久卡住
3. **权限处理错误**：Claude Code 权限配置不当，导致智能体执行被权限提示阻塞
4. **二进制文件发现失败**：Electron 环境下 PATH 配置问题，无法找到 acpx 和 claude 命令
5. **全局资源超限**：缺乏全局智能体数量限制，可能导致系统资源耗尽

这些问题综合导致智能体系统完全无法正常工作，用户的自动化任务无法执行。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 02:12 | 修复二进制文件发现和 PATH 问题 | `6680dcda` |
| 03-08 03:19 | 修复孤儿智能体检测机制 | `bd02440e` |
| 03-08 03:33 | 配置 Claude Code 权限跳过参数 | `6259c39c` |
| 03-08 03:38 | **回滚权限参数 + 添加全局限制** | `eed2530f` |
| 03-08 03:57 | **主要修复**：防止重复智能体执行 | `6688bc73` |

## 根因分析

### 问题 1: 多智能体重复执行同一目标

**文件**: `electron/services/missionExecutorService.ts`

**问题**：孤儿检测逻辑会将已完成的目标重置为 pending 状态，同时 `getNextPendingGoal` 没有基于实际智能体尝试次数进行限制，导致无限重试循环。

```typescript
// 问题代码
function getNextPendingGoal(mission: Mission): MissionGoal | undefined {
    return mission.goals.find(g => g.status === 'pending');
}

// 孤儿检测直接重置状态，不检查是否已被其他智能体完成
goal.status = 'pending';
```

**修复**：添加智能体尝试次数统计和完成状态检查。

```typescript
// 修复代码
function getNextPendingGoal(mission: Mission): MissionGoal | undefined {
    return mission.goals.find(g => {
        if (g.status !== 'pending') return false;

        // Count how many agents have already attempted this goal
        const attempts = mission.agents.filter(a => String(a.goalId) === String(g.id)).length;
        if (attempts > MAX_RETRIES_PER_GOAL + 1) {
            // Too many attempts — block this goal
            g.status = 'blocked';
            g.note = `Blocked after ${attempts} failed attempts`;
            console.log(`[MissionExecutor] 🚫 Goal #${g.id} blocked after ${attempts} attempts`);
            return false;
        }
        return true;
    });
}

// 检查其他智能体是否已完成目标
const otherCompleted = mission.agents.some(a => {
    if (String(a.goalId) !== String(agent.goalId) || a.taskId === agent.taskId) return false;
    const otherTask = allTasks.find(t => t.id === a.taskId);
    return otherTask?.status === 'completed' && otherTask?.result?.success;
});
if (otherCompleted) continue; // Another agent finished this goal, skip
```

### 问题 2: 应用重启后的孤儿智能体检测

**文件**: `electron/services/missionExecutorService.ts`

**问题**：HMR 或应用重启后，任务数据从内存中丢失，但分配给死亡智能体的目标仍保持 'in-progress' 状态，导致永久卡死。

```typescript
// 问题代码 - 只检查运行中的任务
function detectStuckAgents(missions: Mission[]): boolean {
    for (const agent of mission.agents) {
        const task = allTasks.find(t => t.id === agent.taskId);
        if (!task || task.status !== 'running') continue; // 忽略了不存在的任务
        // ...
    }
}
```

**修复**：添加孤儿智能体检测，当任务不存在且分配时间超过 1 分钟时重置目标状态。

```typescript
// 修复代码
// Orphan detection: task doesn't exist in memory (e.g. after HMR/restart)
if (!task) {
    const agentAge = Date.now() - new Date(agent.assignedAt).getTime();
    if (agentAge > 60_000) {
        // Agent assigned >1min ago but task gone — treat as orphan
        goal.status = 'pending';
        logMission(
            mission,
            `Orphan agent ${agent.taskId.substring(0, 8)} (goal #${goal.id}) — task lost after restart, resetting goal`,
            'agent-orphan',
            agent.taskId
        );
        console.log(`[MissionExecutor] 👻 Orphan agent ${agent.taskId.substring(0, 8)} on ${mission.id} goal #${goal.id} — resetting`);
        changed = true;
    }
    continue;
}
```

### 问题 3: Claude Code 权限处理配置错误

**文件**: `electron/tools/agentExecutor.ts`

**问题**：acpx 不支持 `--dangerously-skip-permissions` 参数，导致 "unknown option" 错误。

```typescript
// 问题代码
args = ['--format', 'json', '--approve-all', '--cwd', getWorkspaceRoot(), 'claude', 'exec', '--dangerously-skip-permissions', '--file', '-'];
```

**修复**：移除无效参数，acpx 的 `--approve-all` 已经自动批准所有权限请求。

```typescript
// 修复代码
args = ['--format', 'json', '--approve-all', '--cwd', getWorkspaceRoot(), 'claude', 'exec', '--file', '-'];
```

### 问题 4: Electron 环境下二进制文件发现失败

**文件**: `electron/tools/agentExecutor.ts`

**问题**：Electron 会剥离 shell PATH，`which` 命令可能失败，导致无法找到 acpx 和 claude 命令。

```typescript
// 问题代码 - 仅依赖 which 命令
function getAcpxPath(): string | null {
    try {
        const p = execSync('which acpx', { encoding: 'utf-8' }).trim();
        return p || null;
    } catch {
        return null;
    }
}
```

**修复**：优先检查常见路径，并在进程环境中注入额外的 PATH 目录。

```typescript
// 修复代码
function getAcpxPath(): string | null {
    // Try common paths first (Electron may not have full shell PATH)
    const candidates = [
        path.join(os.homedir(), '.local/share/mise/installs/node/22.22.0/bin/acpx'),
        path.join(os.homedir(), '.local/bin/acpx'),
        '/usr/local/bin/acpx',
    ];
    for (const c of candidates) {
        try {
            if (fs.existsSync(c)) return c;
        } catch {
            /* skip */
        }
    }
    try {
        const p = execSync('which acpx', { encoding: 'utf-8' }).trim();
        return p || null;
    } catch {
        return null;
    }
}

// Ensure PATH includes common tool locations (Electron may strip them)
const extraPaths = [
    path.join(os.homedir(), '.local/bin'),
    path.join(os.homedir(), '.local/share/mise/installs/node/22.22.0/bin'),
    '/usr/local/bin',
    '/opt/homebrew/bin',
];
cleanEnv.PATH = [...extraPaths, cleanEnv.PATH || ''].join(':');
```

### 问题 5: 缺乏全局智能体数量限制

**文件**: `electron/services/missionExecutorService.ts`

**问题**：系统只限制每个任务的智能体数量，但没有全局限制，可能导致同时运行过多智能体。

```typescript
// 问题代码 - 只有单任务限制
const MAX_CONCURRENT_AGENTS_PER_MISSION = 1;
```

**修复**：添加全局智能体数量限制，保护系统资源和预算。

```typescript
// 修复代码
const MAX_GLOBAL_CONCURRENT_AGENTS = 2; // Max agents across ALL missions (budget protection)

const allTasks = listTasks();
const globalRunning = allTasks.filter(t => t.status === 'running' || t.status === 'created').length;

for (const m of missions) {
    if (m.status !== 'active') continue;
    if (globalRunning >= MAX_GLOBAL_CONCURRENT_AGENTS) {
        console.log(`[MissionExecutor] Global agent limit reached (${globalRunning}/${MAX_GLOBAL_CONCURRENT_AGENTS}), skipping ${m.id}`);
        break;
    }
    // ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6680dcda` | 修复智能体执行器 PATH 和硬编码二进制发现 |
| `bd02440e` | 检测重启后的孤儿智能体 — 重置卡住的进行中目标 |
| `6259c39c` | 通过 acpx 向 Claude Code 传递 --dangerously-skip-permissions |
| `eed2530f` | 回滚 acpx 无效参数 + 全局智能体限制 |
| `6688bc73` | 防止多个智能体处理同一目标 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | 智能体无法启动或执行任务 |
| **资源浪费** | 高 | 多个智能体重复执行相同工作 |
| **任务永久卡死** | 高 | 重启后任务无法恢复执行 |
| **权限阻塞** | 中 | 智能体被权限提示阻塞无法继续 |
| **系统资源耗尽** | 中 | 无限制的智能体生成可能消耗过多资源 |

## 经验教训

### 1. 状态管理需要考虑进程重启场景

在分布式或可重启的系统中，持久化状态和内存状态可能不一致。必须实现状态恢复和孤儿资源清理机制。

**行动项**: 为所有长期运行的任务添加心跳检测和状态恢复机制。

### 2. 资源限制应该多层级设计

仅在单一维度（如每任务）限制资源是不够的，需要考虑全局资源限制和级联效应。

**行动项**: 建立资源管理框架，包括全局、用户、任务等多级别限制。

### 3. 外部工具集成需要环境适配

Electron 等特殊环境会改变系统行为（如 PATH 变量），外部工具集成必须考虑环境差异。

**行动项**: 建立外部工具集成的标准流程，包括环境检测和降级处理。

### 4. 重试机制需要防止无限循环

简单的重试逻辑容易产生无限循环，特别是在状态重置场景下。

**行动项**: 为所有重试机制添加最大次数限制和熔断保护。

## 预防措施

### 短期

- [ ] 添加智能体执行状态的集成测试
- [ ] 实现智能体资源使用监控和告警
- [ ] 添加外部工具依赖的健康检查

### 长期

- [ ] 重构智能体生命周期管理，实现完整的状态机
- [ ] 建立分布式任务调度系统，支持故障恢复
- [ ] 实现智能体执行的沙箱隔离机制
- [ ] 添加智能体执行历史和性能分析

## 架构建议

### 推荐的智能体生命周期管理模式

```
任务创建
    │
    ├─ 资源检查 (全局 + 任务级别)
    │       │
    │       ├─ 智能体启动
    │       │       │
    │       │       ├─ 心跳注册
    │       │       └─ 执行监控
    │       │
    │       └─ 状态持久化
    │
    └─ 完成/失败处理
            │
            └─ 资源清理
```

## 相关文档

- `electron/services/missionExecutorService.ts` - 任务执行服务核心逻辑
- `electron/tools/agentExecutor.ts` - 智能体执行器实现
- `electron/server.ts` - API 服务器配置更新