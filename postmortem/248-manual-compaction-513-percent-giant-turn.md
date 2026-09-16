# Postmortem: 手动压缩把上下文从 88% "压"到 513%

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-248 |
| **严重级别** | P1 - 高（核心功能失效，用户公开反馈） |
| **影响范围** | 所有在一个 user 轮次内跑出超长 agent 循环（几百次工具调用）的会话；手动压缩与发送前自动压缩都受影响 |
| **发生时间** | 2026-09-16（用户 X 帖子：「手动压缩上下文从 88% 压缩到 513%，乐」） |
| **复现数据** | 32,000 窗口：700.9%（224,294 tokens）→ 手动压缩"成功"→ 684.7%；二次压缩 compactedCount 0 |
| **修复后数据** | 同一线程：700.9% → 46.9%（15,011 tokens）；35s 慢摘要模型下渲染端压缩在 t+36s 完成，摘要请求 1 次、81,116 字符 |

## 事故描述

用户在一个线程里让 agent 跑了 1,678 次工具调用（13 次失败）。ContextGauge 显示 88% 时点了「立即压缩」，压缩完成横幅显示「31 条消息已摘要」，但 gauge 变成 513%（1,394,661 / 272,000 tokens），弹层里还挂着「Alma API request timed out after 30s」。之后每次压缩都无效，线程实际已不可用。

截图里的三个数字各自对应一个独立缺陷：

1. **31 条消息已摘要但 513%**：被摘要的是 31 条*早期的小消息*，真正撑爆窗口的是最后一条 assistant 行——一个包含几百个工具步骤的 agent 循环——被「保留最后一轮」规则整行保留，压缩前后几乎没差。
2. **timed out after 30s**：渲染端 `fetchWithTimeout` 默认 30s，把还在跑的 POST /compact 掐断报错；服务端其实还在继续。
3. **越压越大 / 反复失败**：服务端 `networkFetch` 默认 30s 的 header 超时 + 3 次重传，非流式的 `generateText` 摘要调用要等整份摘要生成完才有 header，超过 30s 就被 abort 再原样重发；且摘要输入把整条巨型 assistant 行当作一个不可拆的条目送给摘要模型（复现中 859,703 字符 ≈ 215k tokens 发给 32k 窗口的模型）。

## 时间线

| 时间 | 事件 |
|------|------|
| 2026-09-16 | 用户在 X 反馈 513% |
| 2026-09-16 | 隔离实例（mock provider，32k 窗口，802 parts 的巨型 assistant 行）复现：700.9% → 684.7%，二次压缩 compactedCount 0 |
| 2026-09-16 | 修根因 1+2；实测 700.9% → 46.9%，下一轮 wire 请求 59 条消息 / 108,583 字符 / 27 tool call |
| 2026-09-16 | CDP 驱动渲染端手动压缩 + 35s 慢摘要：渲染端不再报超时，但服务端每 ~30s 重发一次摘要请求（7 次）永不完成 → 发现根因 3、4 |
| 2026-09-16 | 修根因 3+4；实测：1 次摘要请求（stream:true，81,116 字符），t+36s 完成，gauge 47% / 15,044 tokens |

## 根因分析

### 根因 1：按"轮"保留使单条巨型 assistant 行永远无法压缩

**文件**: `electron/context-compactor.ts`（`compactContext` / `budgetAwareKeepIndex`）

`budgetAwareKeepIndex` 至少保留最后一个完整轮次（user + 之后所有 assistant/tool）。当最后一轮的 assistant 行本身就超过窗口时，"能压的"只剩前面的小消息，压完仍然超限；再压一次时前面已无东西可压，`compactedCount 0`。DB 里被压的行是整行 `isCompacted:true`，没有任何 part 级粒度。

**修复**：`findWithinTurnPartSplit` 在最后一轮的 assistant 行内按 `step-start` 边界扫描，找到能让保留尾巴 ≤ 80% target 的切点；`compactContext` 把该行拆成 head（并入摘要）与 tail（保留），结果带 `partialCompactions: [{ messageId, keepFromPart }]`。`persistCompactionResult` 把它写成 `metadata.compactedPartsBefore`（基于原行 parts 的绝对偏移，二次压缩累加）；`buildEffectiveMessages` 读到该字段时切掉前 n 个 part，把偏移带进 message.metadata 供下一次压缩接着推进。

实测 DB：`afinal` → `{"compactedPartsBefore":746}`（共 802 parts），u0..a14 `isCompacted:true`，下一轮 wire 请求只含最后 27 个 tool call/result，无悬空 part。

### 根因 2：渲染端 30s 通用超时掐断压缩请求

**文件**: `src/services/chatApiClient.ts`

commit `6eaefd71` 给所有 API 请求加了 30s `fetchWithTimeout`。压缩要调一次大模型，正常就要几十秒，渲染端先报「timed out after 30s」，用户看到失败而服务端仍在跑——UI 状态与真实状态脱节。

**修复**：`request()` 接受 per-call timeout，`compactThread` 用 `COMPACT_REQUEST_TIMEOUT_MS = 10 分钟`。

### 根因 3：服务端 header 级超时 + 重传 vs 非流式摘要调用

**文件**: `electron/network.ts`、`electron/context-compactor.ts`

`networkFetch` 的超时是 header-scoped（`cleanup()` 在 `baseFetch` resolve 后执行），默认 30s，`retryAttempts: 3`。摘要用 `generateText`（非流式）——服务端把整份摘要生成完才返回 header，一份几千 token 的结构化摘要轻松超过 30s → abort → 用同一份巨型 prompt 再发 3 次。`almaTimeoutMs` 覆盖字段只能由自己构造 RequestInit 的调用方使用，穿不过 AI SDK。

**修复**：
- 摘要改用 `streamText` + `consumeStream()` + `await result.text`：header 立即返回，超时不再命中。
- 新增 `x-alma-timeout-ms` / `x-alma-retry-attempts` 提示头（`electron/network-hints.ts`），`networkFetch` 与 `wrapFetchWithProxy` 消费后**剥掉**、绝不发到上游；AI SDK 调用可通过 `headers` 选项传入。摘要调用设 5 分钟超时、0 次重传（重发一份 10 万 token 的 prompt 从来不是想要的行为）。

### 根因 4：摘要输入按"整条消息"截断，单条巨型行不可拆且不按窗口预算

**文件**: `electron/context-compactor.ts`（`formatMessagesForSummary` / `capSummaryInput`）

`capSummaryInput` 只有 1.2M 字符的绝对上限，且按整条 entry 从最旧开始丢、永不丢最新一条。一条 802 parts 的 assistant 行 = 一个 entry（每个 tool result 8k、args 2k 上限）= 859,703 字符，原样发给 32k 窗口的摘要模型；真实事故里 272k 窗口同样会被打爆，摘要模型直接报错，整次压缩回退失败。

**修复**：
- assistant 行在每个 `step-start` 处 flush 成独立 entry（`ASSISTANT (continued):`），cap 可以按步丢弃最旧的步骤。
- `capSummaryInput(formatted, maxInputTokens)` 增加 token 预算，由 `summaryInputTokenBudget(targetTokenLimit, previousSummary)` 推导（target 是摘要模型窗口的 60%，再减去待合并的上一份摘要）。若最新一条 entry 单独就超预算，裁掉它的**开头**（续接最需要的是最近的活动），并标注省略。
- UIMessage 与 ModelMessage 两条路径共用。

实测：摘要请求从 859,703 字符降到 81,116 字符（≈20k tokens ≤ 32k 窗口）。

## 验证方式（隔离实例实测，非单测）

```
env -u ELECTRON_RUN_AS_NODE ALMA_USER_DATA_DIR=<fresh> ALMA_START_HIDDEN=1 pnpm start   # 不用 --watch：他人改 electron/ 会重启 main 打断测试
mock OpenAI-chat provider（type 'custom'，contextWindow 走 capabilityOverrides，SUMMARY_DELAY_MS=35000）
sqlite3 直插 32 行（递增时间戳）+ json_set 写 activePath → GET context-usage → CDP 点 gauge「Compact now」→ 轮询弹层文本 → 再发一轮看 wire 请求
```

- 修前：700.9% → 684.7%，二次压缩 compactedCount 0；35s 慢摘要下服务端每 30s 重发、永不完成
- 修后：700.9% → 46.9%；渲染端弹层 t+36s 回到「Compact now」，显示 47% / 15,044；摘要请求 1 次 / 81,116 字符；下一轮 wire 61 条消息 / 108,975 字符 / 27 tool call + 27 result

## 经验教训

1. **"保留最后一轮"不能是无条件的**。一轮可以无限大（agent 循环），任何 keep 规则都必须有 part 级的退路。
2. **超时要分层看**：渲染端 fetch 超时、服务端 header 超时、流不活动超时是三件事；一个长任务会被其中任何一个掐断。长时间非流式 LLM 调用在 Alma 里基本等于会被 30s header 超时打断——优先用流式。
3. **重传对巨型 prompt 是放大器**：一次失败变三次费用与三倍等待。可覆盖的重传次数必须能穿透 AI SDK（提示头方案）。
4. **摘要输入上限要以摘要模型的窗口为准**，且粒度必须能拆到步骤；"绝对字符上限"在窗口差 40 倍的模型之间毫无意义。
5. **压缩类改动只跑单测不算修好**：DB 行 → buildEffectiveMessages → compactContext → persist → context-usage → UI 之间有多个拼接点，必须在隔离实例上复现原数字、再跑出修后数字。

## 相关

- PM-027 compact-messages-feature、PM-143 compaction-ineffective-token-budget、PM-228 compaction-preserves-false-complete-receipt
- 另发现（未在本次修复）：`electron.vite.config` terser `mangle.properties.regex: /^_/` 会把 `/api/data/import` 的 `_dbId/_parentId/_slotId/_depth/_metadata/_createdAt` 字段名混淆掉，导入静默丢失时间戳与树结构。
