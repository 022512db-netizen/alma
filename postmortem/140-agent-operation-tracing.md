# Postmortem: Turn-end reason 静默丢失与一等公民 Tracing 基础设施

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-140 |
| **严重级别** | P2 - 中 (可观测性缺失，掩盖真实故障) |
| **影响范围** | 所有生成回合的 `turnEndReason`（"为什么这个回合停了"）可观测性 |
| **发现时间** | 2026-06-10 |
| **触发场景** | 超大 context（约 1.5M tokens）下的回合 |
| **相关文件** | `electron/server.ts`, `electron/tools/agentExecutor.ts` |

## 事故描述

用户报告一个 thread "莫名其妙就结束了"：模型调用了 `read_me` 工具，拿到结果后只输出了一句预告文本（"喵～姐姐稍等，给你做一份可点开展开的章节卡片…"），然后回合就终止了，没有实际产出。

排查时发现：该 assistant 消息的 `metadata` 是空的 `{}`，**根本没有记录 `turnEndReason`**。也就是说，"这个回合到底是 `end_turn` 自然结束，还是 `max_tokens` 截断，还是吞掉的错误" —— 这个最关键的诊断信号**从未被持久化**。

更糟的是，第一次排查时给出的结论是"这是干净的 `end_turn`，不是 max-tokens 截断 —— 句子看起来是完整的"。这是一个**把推断当成事实**的错误：当时手里根本没有 finish reason，是从文本"看起来完整"反推了一个貌似合理的故事。这正是要避免的反模式。

## 根因分析

### 根因 1: `turnEndReason` 捕获是事后补挂的脆弱尾巴

捕获逻辑挂在生成结束后的 post-gen 尾部，依赖 `await result.steps` 在 5s 超时内 resolve：

```typescript
// electron/server.ts (事故时)
const USAGE_METRICS_TIMEOUT_MS = 5000;
let allSteps: any[] = [];
try {
    const steps = await withTimeout(result.steps, USAGE_METRICS_TIMEOUT_MS);
    if (steps && steps.length > 0) {
        allSteps = steps;
        console.log(`[Stream] Last step rawFinishReason: ${steps[steps.length - 1].rawFinishReason} ...`); // ← 唯一的日志也在这个 if 里
    }
} catch (stepUsageError) {
    console.warn('Failed to capture step usage metrics:', stepUsageError); // ← 静默吞掉
}
// ...
const turnEndReason = lastStep?.rawFinishReason ?? undefined; // allSteps 空 → undefined
if (turnEndReason !== undefined) postGenMetadata.turnEndReason = turnEndReason;
const hasMetadataChange = Object.keys(postGenMetadata).length > 0; // 全空 → false → 不写库
```

链式后果：`result.steps` 超时（或为空）→ `allSteps = []` → `turnEndReason = undefined` → `postGenMetadata` 为空 → `hasMetadataChange = false` → **不写库，metadata 保持 `{}`**。而唯一打印 `rawFinishReason` 的 `console.log` 也在同一个 `if` 块里，超时时**持久化和日志同时消失**，形成完全的黑屏。

超大 context（1.5M tokens，超过 1M 窗口）正是把 `result.steps` 聚合拖过 5s 预算的典型场景。

### 根因 2: 流式内容与 trace 用两套机制，trace 那套可丢

流式**内容**由独立的增量写入定时器持续落库，所以消息正文完整。但 **trace 元数据**靠 post-gen 尾巴写，是那个可被超时/abort 丢弃的部分。于是出现"完整正文 + 空 trace"的割裂。这就是 "事件丢失 = trace 断裂"。

## 修复方案

核心思路：**tracing 是流式的副产品，不是后装功能**。trace 必须在 step 边界（`onStepFinish`）写入 —— 该回调从流机制内部触发，不依赖 post-gen 的 `await`。

### 1. 一等公民的执行快照（两张表）

新增 `agent_op_traces`（每个生成回合一条 Execution Snapshot）和 `agent_op_trace_steps`（每个 step 一条）。详见 `electron/database-schema.ts`、`electron/database-sqlite.ts`。

关键设计：op 行在**生成开始的瞬间**就以 `status='running'`、`turn_end_reason='unrecorded'`、`source='pending'` 落库。**一个回合永远不可能以静默空白结束** —— 最坏情况是留下诚实的 `unrecorded`，本身就是一个可查询的发现。

### 2. `AgentTracingService`（`electron/services/agentTracingService.ts`）

- `start()` —— 生成开始即建 op 行（幂等）。
- `recordStep()` —— 在 `onStepFinish` 调用，把该 step 真实的 `rawFinishReason` + usage 写库并推进 op 累计值。**这是权威、不可丢的捕获点。**
- `finalize()` —— 在 `onFinish`/`onAbort`/错误路径/post-gen backstop 调用，幂等（首个终态钩子获胜）。只有当**从未**有过 step reason 时才用 fallback 填补，否则保留 step 写入的真值。
- `getLiveTurnEndReason()` —— 供 post-gen 在 `result.steps` 超时时回退取真值（内存优先，DB 兜底）。
- 每个 DB 调用都包了 try/catch，**tracing 失败绝不打断聊天**。

### 3. 关键修复点：post-gen 回退

```typescript
// electron/server.ts
const tracedReason = lastStep?.rawFinishReason == null
    ? agentTracingService.getLiveTurnEndReason(messageStorageId!) : undefined;
const turnEndReason = lastStep?.rawFinishReason ?? tracedReason?.raw ?? undefined;
```

`result.steps` 超时时，trace 已经通过 `onStepFinish` 拿到了真值，message metadata 因此不再是静默空白 —— 直接修掉了本次事故。

### 4. 子 agent 同样接入

`electron/tools/agentExecutor.ts` 的 subagent streamText 用同样的 `start`/`recordStep`/`finalize` 契约接入（surface='subagent'）。

### 5. 检索 API

- `GET /api/threads/:threadId/traces` —— 列出 thread 的执行快照。
- `GET /api/messages/:messageId/trace` —— 单条完整 trace；`?format=tree` 渲染 ASCII Agent Operation 树。

## 经验教训

1. **绝不把推断当 trace。** 当权威信号（provider 的 `rawFinishReason`）没被记录时，结论是"数据缺失 + 丢失它的代码路径"，而不是一个貌似合理的重建。"我无法区分 A 和 B，因为区分它们的数据没被记录"本身是一个完整、合法的结论。
2. **可观测性必须是一等公民，而非事后补挂。** 任何被超时/abort/空结果跳过的"尾巴"都会在最需要的时候丢数据。在 step 边界写、用诚实的 `unrecorded` sentinel 兜底，让"静默空白"在结构上不可能发生。
3. **内容与 trace 不要用两套可丢度不同的机制。** 否则会出现"正文完整、trace 为空"的割裂，误导排查。

## 预防措施

- [x] op 行在生成开始即落库，状态机 `running → completed/aborted/error`，`unrecorded` 为显式 sentinel。
- [x] 真值在 `onStepFinish`（流内部）写入，不依赖 post-gen `await`。
- [x] `finalize` 幂等，覆盖 onFinish / onAbort / 错误 / post-gen backstop 四条终态路径。
- [x] post-gen 在 `result.steps` 超时时从 trace 回退，message metadata 不再静默空白。
- [x] 子 agent 路径同步接入。
