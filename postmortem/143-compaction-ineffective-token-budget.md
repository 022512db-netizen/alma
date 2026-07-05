# Postmortem: 压缩后 Context Usage 不降 & 下一次发送重复触发压缩

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-143 |
| **严重级别** | P1 - 高（核心功能无效） |
| **影响范围** | 所有工具调用密集（agentic）线程的手动 /compact 与自动压缩 |
| **关联** | PM-027（消息压缩功能问题）的后续 |

## 事故描述

用户报告两个现象：

1. 手动 `/compact` 压缩后，继续发送下一条消息时**又多显示一个"压缩结果"**，然后一闪而过。
2. 压缩后 composer 里的 **Context Usage 没有按新的统计更新**（截图显示 458,464 / 200,000 = 229%，压缩前后不变）。

## 根因分析

三个相互叠加的问题：

### 1. `compactContext` 完全忽略 `targetTokenLimit`（核心）

**文件**: `electron/context-compactor.ts`

```typescript
// 问题代码
const { keepRecentMessages, model, onProgress } = options;
// Note: targetTokenLimit is available in options but not currently used
const keepStartIndex = getKeepIndexByTurns(messages, keepRecentMessages);
```

压缩固定原样保留最近 `keepRecentMessages`（默认 4）个对话 turn。在 agentic 线程里，**绝大部分 token 集中在最近几个 turn 的工具调用/结果里**，于是：

- `compactedTokenCount ≈ originalTokenCount`，压缩形同虚设 → Context Usage 不降（现象 2）；
- 下一次发送时预检估算仍 ≥ 阈值 → 自动压缩再次触发 → 又广播一次 `context_compaction_started`/`context_compacted`，TypingIndicator 的压缩结果框再闪一次（5 秒自动隐藏）→ 现象 1。每次发送都会重复，且每次都新增一条 🗜️ indicator 消息。

**修复**：新增 `getBudgetAwareKeepIndex` —— 先按 turn 拆分，再从最旧的 kept turn 开始整 turn 丢入压缩区，直到保留部分 ≤ `targetTokenLimit * 0.8`（最后一个 turn 永远保留）。`compactContext` 与 `compactModelMessages`（prepareStep 路径）都改用它。

### 2. Token 估算器对 AI SDK v5 工具 part 统计严重失真

**文件**: `electron/token-counter.ts`

```typescript
// 问题代码：v5 的 part.type 是 'tool-Bash' 这类，不含 'result'
if (part.type.includes('result')) {
    return `${toolCallId} ${resultText}`.substring(0, 500); // 只对旧式 tool-result 生效
}
return `${toolCallId} ${toolName} ${argsText}`; // v5 part 的 output 完全没被计入
```

v5 typed tool part（`tool-<Name>`、`dynamic-tool`）的 **output 完全不计数**、args 全量计数，`dynamic-tool` 整个不计。估算值与真实用量可双向大幅偏离，阈值判断与压缩收益计算全部基于错误数字。

**修复**：`tool-*` 与 `dynamic-tool` part 的 input 和 output 全量计入（存储的 output 已被 toolResultCleaner 清理过，≈实际发送内容）。

### 3. 手动 compact 把已压缩消息原样喂给压缩器

**文件**: `electron/server.ts` `compactThread`

```typescript
// 问题代码
const messages = dbMessages.map(m => m.message); // 含 isCompacted 消息和旧 indicator 原文
```

与 `generateChatResponse` 的过滤逻辑不一致：重复摘要已死内容、`originalTokenCount` 虚高、turn 边界落进已压缩区。

**修复**：构建与 LLM 实际所见一致的 effective 列表（跳过 `isCompacted`，indicator 换成 summary 注入且保留原 id），再交给 `compactContext`。

### 附带修复

- **预检防抖**（`server.ts`）：`shouldDoCompact` 为 true 时先算 prospective keep 边界，若 ≤0（没有任何可压内容）直接跳过，避免每次发送都闪"Compacting…"。
- **GET /context-usage**：`totalTokens` 改用 `computeTotalContextTokens`（计入 Anthropic 约定下的 cache read tokens），与预检/广播口径一致。

## 经验教训

1. **"预留参数以后再用"是定时炸弹**：`targetTokenLimit` 在签名里存在但实现里被注释掉忽略，所有调用方都以为它生效。参数要么实现、要么从签名删除。
2. **估算器必须随消息 schema 演进**：AI SDK v4→v5 的 part 结构变化让估算器静默失真数月。对外部 SDK 结构做分支判断的代码（`type.includes('result')`）应有针对新结构的测试。
3. **同一数据的多个消费方必须共享过滤逻辑**：LLM 消息构建、手动压缩、usage 估算三处各自实现"跳过已压缩消息"，其中一处漏了就出现本次事故。（PM-027 教训 3 的重演——应抽公共函数。）

## 相关文件

- `electron/context-compactor.ts` — `getBudgetAwareKeepIndex`、`compactContext`、`compactModelMessages`
- `electron/token-counter.ts` — `extractTextFromPart`
- `electron/server.ts` — `compactThread`、pre-request auto-compact 预检、GET context-usage
- `electron/context-compactor.test.ts` — 预算边界与 v5 场景的单测
