# Postmortem: 回合结束事件扇出与回填

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-220 |
| **严重级别** | P2 - 中等（资源浪费 / 后台模型调用异常） |
| **影响范围** | 启用结晶（Crystal）与线索摘要的会话；尤其早于结晶功能上线创建的存量历史线程；以及执行工具模型自检的模型接入流程 |
| **发生时间** | 2026-09-10 17:17:36 ~ 18:43:26 (+0800) |
| **持续时间** | 约 1 小时 26 分 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故的核心是回合结束（turn-end）处理链路缺少两个关键边界约束，导致后台小模型调用失控，并暴露了一个工具模型自检误判问题。

1. **结晶回填整段会话（已实际发生）**：结晶的回合末钩子本应只读取“刚刚结束的用户回合”。但 `extractForThread` 实际上遍历线程中的每一条用户消息，对每个从未处理过的锚点（anchor）都调用一次小模型。因此，在任何早于结晶功能上线的历史线程中，第一次回合结束会扫描整段历史。用户报告单个回合产生了 3 次和 11 次未经请求的后台 tool-model 调用，并且这很可能是免费 tier provider 开始限流的原因。
2. **回合结束事件缺少显式“一次扇出”闩锁（潜在风险）**：同一回合结束有九个广播出口：正常完成、三个错误路径、两个重试耗尽路径、图像生成退出、`finally` 安全网以及用户 Stop。当前这些出口互斥，每个都会提前返回或被 `threadTakenOverByAnotherGeneration` / DB 的 `isGenerating` 检查拦住，因此 happy path、provider 错误路径和 Stop 路径都只广播了一次。但该互斥性是九个分散 early return 的涌现属性，并非被明确写下的规则。下游四个回合末钩子中，有两个会花费小模型调用（结晶、线索摘要），而它们只有 400ms / 600ms 的 debounce。若未来新增第十个出口或重排 return，使两次广播间隔超过 debounce，一个回合将静默执行两轮后台模型工作。
3. **工具模型自检误判 Glob 为能力不足**：自检题“~/Downloads 下有多少文件夹”要求模型必须选择 Bash，但 Glob 同样是合法选择。正确选择 Glob 的模型会被判定为 “capability too weak”。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-10 17:17:36 | fix(crystal): stop the turn-end clerk from backfilling whole conversations | `8a4c180a` |
| 2026-09-10 18:43:26 | fix(server): one turn end, one fan-out | `944ea1e2` |

## 根因分析

### 问题 1：回合结束事件依靠分散 early return 的互斥性，没有显式闩锁

**文件**: `electron/server.ts`

**问题**：  
`thread_generating` 事件的 `isGenerating:false` 分支直接调度 `evaluateGoalAfterTurn`。该广播由九个出口触发，但没有一个“本回合已经扇出过”的标记。下游结晶与线索摘要钩子会花费小模型调用，仅靠 400ms / 600ms debounce 去重。重复广播如果间隔超过 debounce，就会重复执行后台钩子。

```typescript
// 问题代码
if (type === 'thread_generating' && (data as any)?.isGenerating === false && (data as any)?.reason !== 'reset') {
    const goalThreadId = (data as any)?.id as string | undefined;
    if (goalThreadId) {
        queueMicrotask(() => {
            void this.evaluateGoalAfterTurn(goalThreadId).catch(err => console.error('[Goal] evaluation failed:', err));
        });
    }
}
```

**修复**：  
引入每线程的 `turnEndFannedOut` 闩锁。回合开始时清除闩锁，回合结束时仅当闩锁不存在才扇出并立即加入闩锁。这样即使多个出口重复广播，每个真实回合也只允许一次扇出。

```typescript
// 修复代码
private turnEndFannedOut = new Set<string>();

// 回合开始广播是无条件的，因此可以安全地重新打开闸门
if (type === 'thread_generating' && (data as any)?.isGenerating === true) {
    const startedThreadId = (data as any)?.id as string | undefined;
    if (startedThreadId) this.turnEndFannedOut.delete(startedThreadId);
}

if (type === 'thread_generating' && (data as any)?.isGenerating === false && (data as any)?.reason !== 'reset') {
    const goalThreadId = (data as any)?.id as string | undefined;
    if (goalThreadId && !this.turnEndFannedOut.has(goalThreadId)) {
        this.turnEndFannedOut.add(goalThreadId);
        queueMicrotask(() => {
            void this.evaluateGoalAfterTurn(goalThreadId).catch(err => console.error('[Goal] evaluation failed:', err));
        });
    }
}
```

### 问题 2：结晶回合末提取无界遍历所有未处理的历史用户消息

**文件**: `electron/crystal/extractor.ts`

**问题**：  
`extractForThread` 原本对 `thread.messages` 全量遍历，只要是用户消息且未被结晶锚点处理过，就调用小模型处理。这直接突破了“回合末钩子只处理刚结束回合”的语义。在结晶功能上线之前创建的存量线程中，第一次回合结束时所有历史用户消息都会被扫到，造成单回合大量后台模型调用。

```typescript
// 问题代码
const thread = databaseService.getThreadWithMessages(threadId);
if (!thread) return;
const config = getCrystalConfig();
for (const row of thread.messages) {
    if (row.message.role !== 'user') continue;
    const anchorId = row.id;
    if (databaseService.crystalAnchorProcessed(anchorId)) continue;
    databaseService.crystalMarkAnchorProcessed(anchorId);

    const rawText = uiMessageText(row.message) ?? '';
    // ...
}
```

**修复**：  
将处理范围限制为最后 `MAX_TURNS_PER_RUN = 3` 个未处理用户回合。更早的历史积压只做一次廉价的 DB 标记，围栏隔离，既不在当前回合花费模型调用，也不会在下一回合继续排队补跑。

```typescript
// 修复代码
const MAX_TURNS_PER_RUN = 3;

const thread = databaseService.getThreadWithMessages(threadId);
if (!thread) return;
const config = getCrystalConfig();

const unprocessed = thread.messages.filter(row => row.message.role === 'user' && !databaseService.crystalAnchorProcessed(row.id));

// 历史积压只做廉价的 DB 标记，不再补跑模型
for (const stale of unprocessed.slice(0, -MAX_TURNS_PER_RUN)) {
    databaseService.crystalMarkAnchorProcessed(stale.id);
}

for (const row of unprocessed.slice(-MAX_TURNS_PER_RUN)) {
    const anchorId = row.id;
    databaseService.crystalMarkAnchorProcessed(anchorId);

    const rawText = uiMessageText(row.message) ?? '';
    // ...
}
```

### 问题 3：工具模型自检将选择 Glob 的合法答案误判为能力不足

**文件**: `electron/server.ts`

**问题**：  
工具模型自检题目“~/Downloads 下有多少文件夹”被设计为必须使用 Bash。但统计目录下文件夹数量同样可以使用 Glob，模型选择 Glob 并不代表能力薄弱。自检断言错误地要求唯一工具 `Bash`，导致正确答案被拒绝。

```typescript
// 问题代码
const testMessage = '~/Downloads 下有多少文件夹';
const expectedTool = 'Bash';

// ...
const hasExpectedTool = selectedTools.includes(expectedTool as AnalyzableToolKey);
```

**修复**：  
将断言从“必须选择 Bash”放宽为“必须选择 Bash 或 Glob”。该探针真正测试的是模型是否会调用工具，而不是是否选择了我们预设的唯一工具。

```typescript
// 修复代码
const testMessage = '~/Downloads 下有多少文件夹';
const acceptedTools = ['Bash', 'Glob'] as const;
const expectedTool = acceptedTools.join(' or ');

// ...
const hasExpectedTool = acceptedTools.some(tool => selectedTools.includes(tool as AnalyzableToolKey));
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8a4c180a` | fix(crystal): stop the turn-end clerk from backfilling whole conversations |
| `944ea1e2` | fix(server): one turn end, one fan-out |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **后台模型调用浪费** | 高 | 历史线程单回合可产生 3 至 11 次未请求的后台 tool-model 调用 |
| **免费额度耗尽 / 限流** | 高 | 结晶回填很可能导致免费 tier provider 限流，影响正常工具调用 |
| **用户困惑 / 数据新鲜度** | 中 | 结晶与线索摘要可能基于旧消息而非刚结束的回合 |
| **模型自检误判** | 中 | 正确选择 Glob 的工具模型被判定为 capability too weak |
| **潜在重复扇出风险** | 中 | 若重复广播间隔超过 debounce，一个回合可能执行两轮后台模型工作 |

## 经验教训

### 1. 广播扇出必须由显式状态机约束，不能依赖分散返回的互斥性

当前的九个出口“恰好互斥”是多次修改后的涌现结果，不是显式规则。任何新增出口或 return 顺序调整都可能绕过互斥，且失败模式是静默的，不会有人直接看到异常。

**行动项**: 审计服务端所有 `thread_generating` / 回合结束广播与消费者，新增的回合结束出口必须通过统一收口路径；对可能重复触发同一语义的广播增加每线程闩锁或状态机。

### 2. 后台异步钩子必须严格界定输入窗口，历史数据不得自动回填

“刚刚结束的用户回合”应该被翻译成有界窗口，而不是“所有未处理用户消息”。存量数据迁移应该用廉价 DB 标记隔离，而不是让用户的一次普通操作负担整个历史的补跑成本。

**行动项**: 对结晶、线索摘要以及其他回合末后台任务统一建立“窗口 + 积压隔离”策略。任何“补跑”型钩子必须限制在最近 N 个未处理项内，其余积压只做 DB 标记或分批低频处理。

### 3. 模型自检断言不应锁定唯一工具，而应验证“是否进入工具使用流程”

“~/Downloads 下有多少文件夹”这类模糊任务有多种合法工具选择。把工具名精确匹配当作唯一答案，会把正确行为误判为能力不足。

**行动项**: 对存在多解工具选择的模型探针使用可接受工具集合，并明确断言“是否调用工具”而非“是否精确选择某个工具”。

## 预防措施

### 短期

- [ ] 添加回归测试：同一线程重复广播 `thread_generating:false`，且间隔超过 600ms，断言 `evaluateGoalAfterTurn` 仅触发一次
- [ ] 添加回归测试：对包含 N 条未处理用户消息的历史线程触发回合结束，断言仅最后 3 条调用模型，旧消息被标记处理
- [ ] 添加自检测试：`~/Downloads 下有多少文件夹` 同时接受 Bash 与 Glob
- [ ] 在日志中增加每回合小模型调用计数，单回合调用数异常时告警

### 长期

- [ ] 将回合结束的九个出口收敛为统一 `finalizeTurn(threadId, reason)` 函数，由该函数统一负责闩锁与扇出
- [ ] 建立线程回合生命周期状态机，用显式状态转换替代分散的 `isGenerating` 检查
- [ ] 对后台钩子统一引入“窗口 + 积压隔离”策略，避免自动扫描历史
- [ ] 建立模型探针评审机制，将预期工具列表纳入代码评审

## 相关文档

- `electron/server.ts` — 服务端广播处理、回合结束扇出闩锁、工具模型自检逻辑
- `electron/crystal/extractor.ts` — 结晶回合末提取逻辑、回填窗口控制