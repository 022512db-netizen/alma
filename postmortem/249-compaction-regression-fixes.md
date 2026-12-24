# Postmortem: 上下文压缩回归修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-249 |
| **严重级别** | P1 - 高（上下文压缩机制失效，导致上下文严重超限、请求超时/失败） |
| **影响范围** | 使用自动压缩、手动压缩、AutoContinue 续跑的长对话线程；单轮包含大量工具调用的 Agent 任务；小上下文窗口模型（如 32k）用户 |
| **发生时间** | 2026-09-16 ~ 2026-09-17 |
| **持续时间** | 约 5 小时 4 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及上下文压缩系统的多个回归问题，集中表现为“压缩已经成功执行，但实际上下文使用率并未下降甚至继续增长”。

主要表现包括：

1. **手动压缩无效（PM-248）**：单轮包含数百个工具步骤的 Agent 巨型回复行无法被压缩。压缩器保留“最后一轮完整回复”的规则，使得一个巨大的 `assistant` 行被整体保留，即使日志显示“已总结 31 条消息”，上下文使用率仍停留在 500%+。后续再次执行压缩也没有任何效果。

2. **AutoContinue 续跑后压缩失效**：当 Agent 工具循环达到 `MAX_AUTONOMOUS_TOOL_STEPS` 后，AutoContinue 会重建 `streamText`，但重建时使用了未压缩的完整历史 `currentModelMessages`。同时，上一轮调用的 `lastPrepareStepCompactionStep` 门控状态未重置，导致新一轮 step 从 0 开始后，门控计算为 `0 - 100`，整个续跑过程完全禁用回合内压缩。实测续跑请求达到 211 条消息 / 1.35M 字符，最终请求达到 321 条消息 / 2.05M 字符 / 511,886 输入 token，上下文使用率高达 799.8%。

3. **压缩预算忽略固定开销**：压缩目标仍按窗口的 60% 计算，但未扣除系统提示词和活跃工具定义等固定开销。在 32k 小窗口模型上，固定开销可达约 20k token，导致“压缩成功”后仍超过自动压缩触发阈值，每两步触发一次重复压缩。

4. **Token 估算遗漏失败工具调用**：`output-error` 类型的 part 携带 `rawInput` / `errorText`，这些内容同样会发送到模型，但估算器只统计 `input` / `output`，导致预发送自动压缩永远不触发。实测某 262-part 的巨大行线上估算为 420k token，但估算结果仅为 1,027，下一轮发送了 657% 的上下文。

5. **长摘要请求被 30s 超时中断并重试**：手动压缩的摘要请求使用默认 30 秒超时，长时间摘要会被网络层超时中断，巨大提示被重复发送 3 次。

6. **总结输入未按摘要模型窗口限制**：巨型 assistant 行作为整体进入总结器，`capSummaryInput` 无法丢弃旧步骤，且使用无意义的 1.2M 字符上限。实测单个最新条目达到 859,703 字符，修复后可裁剪至 81,116 字符。

这是一起上下文压缩核心机制失效的严重功能回归，直接导致高 token 消耗、请求失败和用户手动压缩无效。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 19:52 | 修复手动压缩无法压缩巨型单轮回复（PM-248），并修复超时、流式处理和总结输入上限 | `fa25201e` |
| 2026-09-17 00:56 | 修复 AutoContinue 后压缩状态丢失、压缩预算忽略固定开销、Token 估算遗漏失败工具调用 | `a8ae387b` |

## 根因分析

### 问题 1: 巨型单轮 Agent 行无法被压缩，手动压缩“压缩”后使用率反而升高

**文件**: `electron/context-compactor.ts`, `electron/compaction-view.ts`

**问题**：压缩 keep-boundary 逻辑遵循“保留最后一轮完整回复”的规则。当最后一个回复是一个包含数百个工具步骤的巨型 `assistant` 行时，该行会被整体保留，无法进行行内部分压缩。结果：日志显示“31 条消息已总结”，但上下文使用率仍为 500%+，后续压缩也不会改善。

```typescript
// 问题代码 — buildEffectiveMessages 仅按整行处理，巨型 assistant 行被原样保留
if (row.metadata?.isCompacted) continue;
// ...
messages.push(row.message);
```

**修复**：新增 `findWithinTurnPartSplit`，在超长 assistant 行内部查找 step-start 边界。边界之前的 completed tool steps 参与总结，边界之后的尾部继续保持活跃。偏移量以 `metadata.compactedPartsBefore` 持久化，`buildEffectiveMessages` 根据偏移量对行进行切片。

```typescript
// 修复代码 — 根据 compactedPartsBefore 对部分压缩行进行切片
const compactedPartsBefore = partialCompactionOffset(row);
if (compactedPartsBefore === null) {
    pushRow(messages, row, row.message);
    continue;
}
const parts = row.message.parts || [];
if (compactedPartsBefore >= parts.length) continue;
pushRow(messages, row, {
    ...row.message,
    parts: parts.slice(compactedPartsBefore),
    metadata: { ...(row.message.metadata as Record<string, unknown> | undefined), compactedPartsBefore },
});
```

### 问题 2: AutoContinue 重建 streamText 时丢失压缩状态并恢复完整未压缩历史

**文件**: `electron/server.ts`

**问题**：达到 `MAX_AUTONOMOUS_TOOL_STEPS` 后，AutoContinue 会创建一个新的 `streamText` 调用。但是：

1. 新的 `streamText` 从 `currentModelMessages` 重建，而 `currentModelMessages` 是完整未压缩历史。
2. `lastPrepareStepCompactionStep` 仍是上一次调用的步骤号，新调用中 step 从 0 重新计数，门控逻辑计算 `0 - 100`，导致回合内压缩在整个续跑过程中被禁用。

实测续跑请求达到 211 条消息 / 1.35M 字符，最终请求达到 321 条消息 / 2.05M 字符 / 511,886 输入 token，上下文使用率 799.8%。

```typescript
// 问题代码 — continuation 从完整历史重建，门控状态沿用上一轮调用
let lastPrepareStepCompactionStep = -Infinity;
// ...
// 下一次 streamText 创建时未重置，step 从 0 重新开始，门控计算 0 - 100
```

**修复**：`prepareStep` 现在记录 `latestStepInputMessages`（最后一步实际发送的消息集合）。AutoContinue 恢复时从 `latestStepInputMessages` + 最后一步的响应消息恢复，而不是从完整历史恢复。同时，在每次 `streamText` 调用顶部重置门控状态：

```typescript
// 修复代码 — 每次 streamText 调用前重置压缩门控状态
lastPrepareStepCompactionStep = -Infinity;
allowOneExtraStepAfterCompaction = false;
latestStepInputMessages = undefined;
```

### 问题 3: 压缩预算未扣除固定请求开销，小窗口模型重复压缩

**文件**: `electron/context-compactor.ts`, `electron/server.ts`

**问题**：压缩目标直接使用 `Math.floor(contextWindow * 0.6)`，只考虑消息本身，未扣除系统提示词和工具定义的固定开销。在 32k 窗口上，固定开销约 20k token，占窗口一半以上，导致压缩后消息总 token 仍然超过自动压缩阈值，每两步触发一次无意义的重复压缩。

```typescript
// 问题代码 — 仅按消息本身计算 60% 窗口预算
const prospectiveKeepIndex = getBudgetAwareKeepIndex(
    messagesWithMemory,
    configuredKeepRecentMessages,
    Math.floor(contextWindow * 0.6)
);
```

**修复**：新增 `compactionTargetTokenLimit(contextWindow, fixedOverheadTokens)`，从 60% 窗口目标中扣除固定开销，并设置 15% 窗口的下限。预发送、回合内压缩和 churn guard 均使用该目标。

```typescript
// 修复代码 — 扣除固定开销，并设置 15% 下限
export function compactionTargetTokenLimit(contextWindow: number, fixedOverheadTokens = 0): number {
    const target = Math.floor(contextWindow * 0.6);
    const floor = Math.floor(contextWindow * 0.15);
    return Math.max(floor, target - Math.max(0, Math.floor(fixedOverheadTokens)));
}
```

调用处：

```typescript
// 修复代码 — 使用固定开销后的压缩目标
const prospectiveTarget = compactionTargetTokenLimit(contextWindow, fixedOverheadTokens);
const prospectiveKeepIndex = getBudgetAwareKeepIndex(messagesWithMemory, configuredKeepRecentMessages, prospectiveTarget);
```

### 问题 4: Token 估算器忽略失败工具调用（output-error parts）

**文件**: `electron/token-counter.ts`, `electron/server.ts`

**问题**：`output-error` 类型的 part 携带 `rawInput` / `errorText`，这些内容与 `input` / `output` 一样会发送到模型。但 token 估算器只统计 `input` / `output`，导致严重低估线上上下文大小。实测某 262-part 的巨型行线上为 420k token，估算结果仅为 1,027，导致预发送自动压缩从未触发，下一轮请求发送了 657% 的上下文。

**修复**：将 `output-error` 的 `rawInput` / `errorText` 纳入 token 估算。修复后同一行估算为 402,510 token，下一轮自动压缩正确触发，上下文使用率从 410.7% 降至 8,989 token。

由于本次 diff 未包含 `token-counter.ts` 的逐行变更，此处以修复前后实测数据说明：

| 场景 | 修复前 | 修复后 |
|------|--------|--------|
| 线上实际 token | 420,000 | 420,000 |
| 估算 token | 1,027 | 402,510 |
| 下一轮自动压缩 | 未触发，发送 657% | 触发，压缩后 8,989 token |

### 问题 5: 长摘要请求使用默认 30 秒超时，被网络层中断并重试

**文件**: `src/services/chatApiClient.ts`, `electron/network-hints.ts`, `electron/network.ts`, `electron/server.ts`

**问题**：手动压缩时，`compactThread` 使用默认 30 秒请求超时。慢速总结模型（如 35s 才能完成）会触发渲染端超时，同时服务端仍继续工作，导致用户看到“timed out”错误。网络层的 `networkFetch` 超时也会中断长摘要，巨大提示被重复发送 3 次。

**修复**：

- `compactThread` 使用 10 分钟请求超时替代默认 30 秒。
- 总结器改为流式执行（`streamText` + `consumeStream` + `await text`），避免网络层 30 秒超时中断长摘要。
- 新增 `x-alma-timeout-ms` / `x-alma-retry-attempts` 提示头，由 `networkFetch` / `wrapFetchWithProxy` 剥离，不会发送到上游。AI SDK 调用方可通过这些头按调用设置超时和重试策略；总结器使用 5 分钟超时 / 0 次重试。

### 问题 6: 总结输入未按摘要模型窗口限制，巨大最新条目无界

**文件**: `electron/context-compactor.ts`, `electron/server.ts`

**问题**：巨型 assistant 行作为整体进入总结器，`capSummaryInput` 无法按步骤丢弃旧内容。旧版使用一个无意义的 1.2M 字符上限，无法适配摘要模型的真实窗口。实测最新条目达到 859,703 字符，超出摘要模型可处理范围。

**修复**：总结器输入按摘要模型窗口进行 token 预算限制。助手行按步骤单独发出，`capSummaryInput` 可以丢弃过旧的步骤；token 预算由 `targetTokenLimit` 推导；过大的最新条目从其开头裁剪。实测 859,703 字符的巨型条目被裁剪至 81,116 字符。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fa25201e` | 修复手动压缩无效（PM-248）：支持 giant turn 部分压缩、渲染端超时、总结器流式执行、总结输入窗口限制 |
| `a8ae387b` | 修复 AutoContinue 后压缩失效、压缩预算扣除固定开销、Token 估算计入失败工具调用 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **上下文严重超限** | 高 | AutoContinue 续跑后上下文使用率达到 799.8%，单请求达 511,886 输入 token |
| **压缩失效** | 高 | 手动压缩报告成功但实际使用率不下降，后续压缩也无效果 |
| **高 token 成本** | 高 | 未压缩历史重复发送，大量 token 被浪费 |
| **请求超时/失败** | 高 | 长摘要请求被 30s 超时中断，提示被重复发送 3 次 |
| **用户困惑** | 中 | 自动压缩在小窗口模型上反复触发，界面反复闪烁压缩结果 |
| **性能退化** | 中 | 巨型未压缩消息导致模型响应缓慢、内存占用升高 |

## 经验教训

### 1. 压缩预算必须扣除固定开销并设置下限

压缩目标不能简单等同于“窗口的 60%”。每次请求还包含系统提示词和工具定义等固定开销，必须从消息预算中扣除。同时需要设置下限，避免在极小窗口上计算出不可用的消息预算，导致“压缩后仍然超限”的死循环。

**行动项**：为所有上下文窗口相关计算建立统一预算抽象，固定开销必须进入压缩目标、预发送检查和 churn guard。

### 2. 跨 streamText 续跑必须显式恢复和重置压缩状态

AutoContinue 会创建新的 `streamText`，步骤号从 0 重启。如果压缩门控状态沿用上一次调用的 `lastPrepareStepCompactionStep`，将直接禁用整个续跑过程的压缩。任何跨调用状态都需要在调用边界显式初始化或恢复。

**行动项**：审查所有 `streamText` 边界，确保压缩状态、步骤计数、恢复点等都有明确的初始化/恢复逻辑，并添加 AutoContinue 集成测试。

### 3. Token 估算必须覆盖所有实际发送的内容类型

`output-error` 的 `rawInput` / `errorText` 同样会发送到模型，如果估算器只统计正常 `input` / `output`，将严重低估线上 token，导致自动压缩永不触发。

**行动项**：为 token 估算器建立“发送内容类型清单”，每种 part 类型都需有对应的估算规则，并用实测线上请求数据定期校验。

### 4. 长耗时 AI 调用需要独立于通用网络层超时的超时和重试策略

通用网络层 30 秒超时可以保护普通请求，但对摘要等长耗时 AI 操作是有害的。必须为不同 AI SDK 调用提供按调用配置的超时和重试能力，避免一条慢摘要被中断并重试多次。

**行动项**：推广 `x-alma-timeout-ms` / `x-alma-retry-attempts` 提示头机制，审计所有 AI SDK 调用，配置合理的超时和重试策略。

## 预防措施

### 短期

- [ ] 添加小上下文窗口 + 固定开销场景的压缩预算单元测试
- [ ] 添加 AutoContinue 后压缩状态重置与恢复的集成测试
- [ ] 添加 `output-error` parts token 估算的单元测试
- [ ] 为手动压缩添加长摘要超时测试，确保 30s 默认超时不再影响摘要请求
- [ ] 添加巨型单轮 agent 行部分压缩（`findWithinTurnPartSplit`）的单元测试

### 长期

- [ ] 建立统一的上下文压缩预算模型，所有压缩入口共享同一套 `compactionTargetTokenLimit` 逻辑
- [ ] 实现压缩上下文生命周期管理，确保 `streamText` 重建时压缩状态、恢复点和门控状态自动初始化
- [ ] 建立 token 估算与实际线上 token 用量的定期校验机制，避免估算漂移
- [ ] 对所有 AI SDK 调用推行按调用超时和重试头，替代通用网络超时
- [ ] 支持并完善行内部分压缩（part-level compaction），覆盖单轮超长回复场景

## 相关文档

- `electron/context-compactor.ts` - 压缩算法、部分压缩、预算计算、总结输入上限
- `electron/compaction-view.ts` - 有效消息构建与 `compactedPartsBefore` 偏移处理
- `electron/server.ts` - 自动压缩、手动压缩、AutoContinue、prepareStep 门控、固定开销
- `electron/token-counter.ts` - Token 估算器，修复 output-error parts 统计
- `electron/token-counter.test.ts` - Token 估算器测试
- `electron/context-compactor.test.ts` - 压缩行为单元测试
- `electron/compaction-view.test.ts` - `compactedPartsBefore` 部分压缩单元测试
- `electron/midTurnCompaction.integration.test.ts` - 回合内压缩集成测试
- `electron/network-hints.ts` - `x-alma-timeout-ms` / `x-alma-retry-attempts` 提示头
- `electron/network.ts` - 网络层超时与提示头剥离
- `src/services/chatApiClient.ts` - 渲染端压缩请求超时配置
- `electron/database-schema.ts` - `metadata.compactedPartsBefore` 数据 schema
- `postmortem/248-manual-compaction-513-percent-giant-turn.md` - 关联事故 PM-248 文档