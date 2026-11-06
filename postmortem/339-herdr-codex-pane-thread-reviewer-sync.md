# Postmortem: Herdr Codex 面板线程审批与消息同步问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-339 |
| **严重级别** | P1 - 严重（核心会话归属错误，跨面板消息串线） |
| **影响范围** | 使用 Herdr 管理 Codex 面板，尤其在同一个工作目录中打开多个 Codex 面板，或 Codex 触发了审批 reviewer（guardian）的用户 |
| **发生时间** | 2026-11-06（缺陷在 Codex 0.165+ / 审批 reviewer 场景下已存在） |
| **持续时间** | 修复提交间隔约 35 秒（`3ed1aecb` 17:55:04 → `cc075b53` 17:55:39）；缺陷实际潜伏时间未量化 |
| **修复 Commits** | 2 个 |

## 事故描述

Herdr 的 Codex 会话查找器存在两个紧密相关的会话归属缺陷。

第一个问题集中在 Codex 0.165+ 之后的行为变化：每个 Codex TUI 的 rollout 由 app-server daemon 统一写入，面板自己的进程不再持有独占 rollout。这导致同一目录下多个等待中的 Codex 面板都能“匹配”到同一批线程。旧的查找器采用“最新进程优先获取其启动后的最早线程”的启发式策略，在以下场景中会发生串线：

- 较早启动的 Codex 先写入了线程；
- 较新的 Codex 从 `/resume` picker 恢复了一条旧线程。

结果是：一个 Codex 面板的聊天视图显示了另一个面板的 transcript，另一个面板则保持空白，或错误地显示第一个面板的线程。这是典型的多面板同目录下的线程归属竞争问题，来自 Discord 用户 antigenus 的报告。

第二个问题与审批 reviewer（guardian）相关。Codex 0.165/0.166 会在聊天所在的 session 目录中，以旁路线程的方式运行审批 reviewer。这个 reviewer 线程拥有自己的 rollout，并且通常在聊天主线程之后开始。早前 Alma/Herdr 的查找器会把目录中最新的 rollout，或进程最近打开的 rollout，当作面板的新主线程，于是面板会跳到 reviewer 上。聊天视图里只剩如下内容：

```json
{"risk_level":...,"outcome":"allow","rationale":...}
```

0.4.472 只是隐藏了 reviewer 的提示词，并没有解决线程归属问题。修复后，带 subagent/internal 来源或 `guardian_review`/`subagent`/`memory_consolidation` 等 `thread_source` 的线程不再被视为主面板线程；已经错误停留在 side thread 上的面板会回到其聊天主线程；reviewer 产生的 JSON verdict 也会从 Codex transcript 中移除。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-06 17:55:04 +0800 | 修复同目录多 Codex 面板线程归属竞争，禁止一个面板获取另一个面板启动的线程（Discord: antigenus） | `3ed1aecb` |
| 2026-11-06 17:55:39 +0800 | 修复审批 reviewer 抢占 Codex 面板，以及 reviewer 的 JSON verdict 未进入聊天的问题 | `cc075b53` |

## 根因分析

### 问题 1：Codex 0.165+ daemon 写入 rollout 后，多面板线程归属存在歧义

**文件**: `electron/herdr/codex-session.ts`

**问题**：在 Codex 0.165+ 之前，面板自身进程通常会打开自己的 rollout，因此查找器可以相对可靠地判断“这个进程已经拥有哪个线程”。但是 Codex 0.165+ 之后，每个 TUI 的 rollout 由 app-server daemon 统一写入，面板自己的进程不再持有独占 rollout。此时，同一目录中的两个 Codex 面板都会满足“某个线程在它们启动之后开始”的条件。

旧算法按进程启动时间倒序排列，然后让每个进程获取其启动后最早的、且尚未被认领的 rollout：

```typescript
// 问题代码：最新进程优先，可能抢走另一个面板启动的线程
for (const p of [...own.values()].sort((a, b) => b.started - a.started)) {
    const open = p.rollout && !stale.has(p.paneId) ? this.meta(p.rollout) : null;
    if (open) {
        if (!claimed.has(open.id)) give(p.paneId, open.id);
        else given.add(p.paneId);
        continue;
    }
    if (p.resume) {
        if (!claimed.has(p.resume)) give(p.paneId, p.resume);
        else given.add(p.paneId);
        continue;
    }
    if (p.resumed) continue;

    const cwd = waiting.find(w => w.pane_id === p.paneId)?.cwd;
    const first = rollouts
        .filter(r => r.tui && r.cwd === cwd && r.started >= p.started - PROCESS_SLACK_MS && !claimed.has(r.id))
        .sort((a, b) => a.started - b.started)[0];
    if (first) give(p.paneId, first.id);
}
```

当两个进程都有资格认领同一条 rollout 时，较新的进程会先拿走它。这就在旧 Codex 先写入线程时发生了串线。

**修复**：引入“排他性可认领”判断。一个线程只有在**同目录下没有其他等待中的 Codex 面板也可能启动它**时，才交给当前面板。同时，一个面板获得线程后立即停止竞争，使其他同目录面板重新参与匹配：

```typescript
// 修复代码：增加 given 集合和 alone 判断
const given = new Set<string>();

const couldBegin = (q: Pane, r: Rollout) => {
    if (given.has(q.pane_id) || q.cwd !== r.cwd) return false;
    const proc = own.get(q.pane_id);
    if (!proc) return r.started >= (this.firstSeen.get(q.pane_id) ?? t) - LEAD_MS;
    if (proc.resume || proc.resumed) return false;
    if (proc.rollout && !stale.has(q.pane_id) && this.meta(proc.rollout)) return false;
    return r.started >= proc.started - PROCESS_SLACK_MS;
};

const alone = (paneId: string, r: Rollout) =>
    !waiting.some(q => q.pane_id !== paneId && couldBegin(q, r));

const give = (paneId: string, sessionId: string) => {
    this.reported.add(sessionId);
    claimed.add(sessionId);
    given.add(paneId);
    out.push({ paneId, sessionId });
};

// 面板获得线程后不再竞争，因此需要循环重新检查其目录邻居
for (let more = true; more; ) {
    const before = out.length;
    this.matchProcesses(own, stale, rollouts, registry, claimed, given, cwdOf, alone, give, t);
    more = out.length > before;
}
```

在 `matchProcesses` 中，普通 rollout 的认领也必须满足 `alone`：

```typescript
const first = rollouts
    .filter(r => r.tui && r.cwd === cwd && r.started >= p.started - PROCESS_SLACK_MS && !claimed.has(r.id))
    .sort((a, b) => a.started - b.started)[0];
if (first && alone(p.paneId, first)) give(p.paneId, first.id);
```

对于 `/resume` picker 恢复的场景，同样加入 `alone` 检查，避免一个面板恢复旧线程时抢占另一个面板启动的新线程：

```typescript
if ([...options].some(([other, l]) => other !== paneId && l.some(o => o.id === r.id))) continue;
// Begun by another pane's Codex that is still waiting for its thread: that one's.
if (!alone(paneId, r)) continue;
give(paneId, r.id);
```

### 问题 2：旧 finder 的 session label 不会被重新评估

**文件**: `electron/herdr/core-source.ts`

**问题**：Herdr 通过 `alma.session.by` label 标记会话是由哪个版本的 finder 识别的。旧 label 一旦写入，就可能在终端的后续更新中不被重新检查。`codex-2` finder 存在上述多面板归属错误，但已经打上 `codex-2` 标签的终端不会重新评估，导致修复后仍可能沿用错误会话。

```typescript
// 问题代码
const FOUND_BY = 'codex-2';
```

**修复**：将 finder 版本