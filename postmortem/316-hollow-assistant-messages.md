# Postmortem: 修复空内容助手消息问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-316 |
| **严重级别** | P1 - 高 (核心对话功能不可用) |
| **影响范围** | 所有使用 OpenAI 兼容协议且对助手消息执行严格校验的供应商/场景；含有空内容助手消息的历史线程 |
| **发生时间** | 2026-11-03 23:59（修复提交时间，缺陷潜伏时间未追踪） |
| **持续时间** | 约 6 秒（两个修复提交间隔：`b4ca51dc` 23:59:04，`47bf9db2` 23:59:10） |
| **修复 Commits** | 2 个 |

## 事故描述

当应用生成或保留“空内容助手消息”（hollow assistant message）时——即一条助手消息仅包含 `step-start`、仅包含 `reasoning`，或仅包含空白文本——该消息会被发送到上游模型供应商。由于它既没有 `content`，也没有 `tool_calls`，严格遵循 OpenAI 兼容协议的端点会拒绝整个请求，并返回：

```
400 Invalid assistant message: content or tool_calls must be set
```

一旦某个历史线程中存在这样的消息，该线程之后发起的**每一次请求**都会失败，导致对话完全卡死，用户无法继续使用该线程，除非手动删除或重新生成相关消息。

该问题的根源有三个：

1. **压缩器可能切割出空尾部**：上下文压缩在“轮次内部”寻找切割点时，只考虑了 token 预算，没有校验切割后保留的助手消息尾巴是否仍包含有效内容。当切割点落在最后一个空步骤（只有 `step-start` 或仅有 `reasoning`）时，压缩后会留下一个空壳助手消息。
2. **发送链路缺少最后防线**：即使历史消息中已经存在空内容助手消息（例如中止/错误的回合），`normalizeMessagesForConversion`、`sanitizeModelMessages` 以及自动续写/引导的 prompt 组装路径都没有将其丢弃。
3. **摘要器故障导致压缩失败后无重试**：摘要器调用失败（例如上游返回 `too_few_groups`）会直接导致压缩失败，用户手动点击“立即压缩”时会看到原始上游错误，进一步加剧线程不可用的体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 23:59:04 | fix(chat): 在发送链路、模型消息清洗、自动续写/引导 prompt 循环中丢弃空内容助手消息 | `b4ca51dc` |
| 2026-11-03 23:59:10 | fix(compaction): 压缩器优雅降级，不再切割出空尾部；摘要器失败时在缩小转录本上重试一次 | `47bf9db2` |

## 根因分析

### 问题 1: 压缩器切割边界未验证尾部内容，可生成空壳助手消息

**文件**: `electron/context-compactor.ts`

**问题**：`findWithinTurnPartSplit` 在遍历 `message.parts` 时，只判断 `isPartStepBoundary(message.parts[p])`，没有验证从该边界切割后保留的尾部是否仍包含至少一个可被上游接受的内容部分（文本、文件或工具步骤）。如果一个步骤只有 `step-start`、`reasoning` 或空白文本，切割到该步骤的边界后，尾部助手消息将变成“空壳”。

```typescript
// 问题代码（切割前）
for (let p = 1; p < message.parts.length; p++) {
    if (!isPartStepBoundary(message.parts[p])) continue;
    const tailTokens = userTokens + estimateMessageTokens({ ...message, parts: message.parts.slice(p) }) + suffixTokens[i + 1];
    best = { messageIndex: i, partIndex: p, turnStartIndex, fits: tailTokens <= keptBudget };
    if (best.fits) return best;
}
```

**修复**：在确认边界后，增加对切割后剩余 part 序列的内容检查。只有 `hasAssistantContentParts(message.parts.slice(p))` 为真时，才将该边界作为候选。这确保了压缩器永远不会产生一个只有 `step-start`、`reasoning` 或空白文本的助手消息尾部。

```typescript
// 修复代码（切割后）
for (let p = 1; p < message.parts.length; p++) {
    if (!isPartStepBoundary(message.parts[p])) continue;
    // 边界如果落在空步骤上（只有 step-start 或 reasoning），
    // 会导致上游收到既无 content 也无 tool_calls 的助手消息。
    if (!hasAssistantContentParts(message.parts.slice(p))) continue;
    const tailTokens = userTokens + estimateMessageTokens({ ...message, parts: message.parts.slice(p) }) + suffixTokens[i + 1];
    best = { messageIndex: i, partIndex: p, turnStartIndex, fits: tailTokens <= keptBudget };
    if (best.fits) return best;
}
```

---

### 问题 2: 单轮多行消息缺少行边界切割，压缩只能“全留或全折”

**文件**: `electron/context-compactor.ts`

**问题**：一轮对话往往由多个单步助手行组成（自动续写、用户引导、达到输出上限被截断后继续）。旧逻辑只在单个助手消息的 `parts` 内部寻找边界，无法在**同一轮内的后续助手行起始处**进行切割。结果是，对于“一个用户消息 + 多个助手消息行”的最终轮，压缩器要么保留整轮（可能超出预算），要么把整轮折叠进摘要（丢失所有新内容），无法优雅地把前几行折叠、保留最后一行。

```typescript
// 问题代码：缺少对后续助手行起始边界的检查
for (let i = turnStartIndex + 1; i < messages.length; i++) {
    const message = messages[i];
    if (message.role !== 'assistant' || !Array.isArray(message.parts)) continue;
    for (let p = 1; p < message.parts.length; p++) {
        // 只在同一个 message 内部寻找 part 边界
        ...
    }
}
```

**修复**：在遍历 `messages` 时，新增对“同一轮中后续 assistant 行起始处”的边界处理。当 `i > turnStartIndex + 1` 且该行包含有效内容时，以 `partIndex: 0` 作为候选边界。同时，`compactContext` 新增 `split.partIndex === 0` 分支，将同一轮前面的助手行折叠进摘要，保留从该行开始的剩余消息。

```typescript
// 修复代码：行级切割
if (i > turnStartIndex + 1 && hasAssistantContentParts(message.parts)) {
    const tailTokens = userTokens + suffixTokens[i];
    best = { messageIndex: i, partIndex: 0, turnStartIndex, fits: tailTokens <= keptBudget };
    if (best.fits) return best;
}
```

```typescript
// compactContext 新增的分支
} else if (split && split.partIndex === 0) {
    const { messageIndex, turnStartIndex } = split;
    const turnUser = messages[turnStartIndex];
    const keepTurnUser = isTurnStart(turnUser);
    messagesToCompact = messages.slice(0, messageIndex);
    messagesToKeep = [...(keepTurnUser ? [turnUser] : []), ...messages.slice(messageIndex)];
    compactedMessageIds = messagesToCompact.filter(m => !keepTurnUser || m.id !== turnUser.id).map(m => m.id);
    compactedMessageCount = compactedMessageIds.length;
}
```

---

### 问题 3: 发送链路缺少“空壳助手消息”最后防线

**文件**: `electron/assistant-content.ts`（新增）、`electron/modelMessageSanitizer.ts`、`electron/server.ts`

**问题**：即使历史消息中已经存在空内容助手消息（例如回合在首个 token 前中止、产出 reasoning 后失败等），发送路径也不会将其过滤。`sanitizeModelMessages` 过去只处理损坏的 tool-result payload，对于“既无文本也无工具调用”的助手消息没有判空。导致已经坏掉的历史线程无法再次发送。

```typescript
// 问题代码：sanitizeModelMessages 在清理后直接返回
return { messages: changed ? next : messages, stats: { dropped } };
```

**修复**：新增 `electron/assistant-content.ts`，集中定义“助手消息可承载内容”的标准，并提供 `isHollowAssistantModelMessage`、`dropHollowAssistantModelMessages` 等工具函数。在 `sanitizeModelMessages` 的返回路径上，调用 `dropHollowAssistantModelMessages` 作为最后一道防线；同时在 `normalizeMessagesForConversion` 和自动续写/引导 prompt 循环中也进行丢弃。

```typescript
// 修复代码：模型消息清理后再次过滤空壳助手消息
const withoutHollow = dropHollowAssistantModelMessages(changed ? next : messages);
```

新增的核心判定逻辑：

```typescript
// electron/assistant-content.ts
export function isHollowAssistantModelMessage(message: ModelMessage): boolean {
    if (message.role !== 'assistant') return false;
    const content = message.content as unknown;
    if (typeof content === 'string') return !isNonBlankText(content);
    if (!Array.isArray(content)) return true;
    return !content.some(part => {
        if (!part || typeof part !== 'object') return false;
        const { type, text } = part as AnyPart;
        if (type === 'text') return isNonBlankText(text);
        return type !== 'reasoning';
    });
}
```

---

### 问题 4: 压缩视图可能生成空尾助手行

**文件**: `electron/compaction-view.ts`

**问题**：`buildEffectiveMessages` 在处理 `compactedPartsBefore` 时，只检查了 `compactedPartsBefore >= parts.length` 的情况（即整个消息被折叠）。但如果折叠后剩余的 live tail 只有 `step-start`、`reasoning` 或空白文本，该行仍然会被发送，形成一个空壳助手消息。

```typescript
// 问题代码：只跳过整体折叠的行
summarySlot ??= messages.length;
if (compactedPartsBefore >= parts.length) continue;
pushRow(messages, row, {
    ...row.message,
    parts: parts.slice(compactedPartsBefore),
});
```

**修复**：在推送有效行之前，使用 `hasAssistantContentParts` 检查剩余部分。如果助手行的 live tail 不再包含任何内容部分，则直接跳过该行，不再生成空壳。

```typescript
// 修复代码：跳过 live tail 为空的助手行
if (compactedPartsBefore >= parts.length) continue;
if (row.message.role === 'assistant' && !hasAssistantContentParts(parts.slice(compactedPartsBefore))) continue;
pushRow(messages, row, {
    ...row.message,
    parts: parts.slice(compactedPartsBefore),
});
```

---

### 问题 5: 摘要器失败直接导致压缩整体失败，且无降级重试

**文件**: `electron/context-compactor.ts`

**问题**：`compactContext` 直接调用 `generateSummaryText`。一旦摘要器调用失败（例如上游 4xx/5xx、网关因转录本过大或形状异常而拒绝、空回复等），整个压缩过程直接失败。用户手动点击“立即压缩”时会看到原始上游错误，无法恢复。

```typescript
// 问题代码：直接调用且无重试
const request = buildSummarizationRequest(formattedMessages, previousSummary);
summary = await generateSummaryText(model, request);
```

**修复**：新增 `summarizeWithOneRetry` 包装函数。第一次摘要调用失败或返回空摘要时，会先记录警告，然后在**减半预算的转录本**上重试一次（优先丢弃最旧的条目）。只有第二次失败才真正报告错误，压缩流程可以优雅降级。

```typescript
// 修复代码：失败后重试一次
summary = await summarizeWithOneRetry(
    model,
    () => buildSummarizationRequest(formattedMessages, previousSummary),
    () => buildSummarizationRequest(
        formatMessagesForSummary(rest, Math.max(2_000, Math.floor(inputBudget / 2))),
        previousSummary
    )
);
```

新增的重试函数：

```typescript
async function summarizeWithOneRetry(
    model: LanguageModel,
    request: () => { instructions: string; prompt: string },
    smallerRequest: () => { instructions: string; prompt: string }
): Promise<string> {
    let firstError: unknown;
    try {
        const summary = await generateSummaryText(model, request());
        if (summary && summary.trim()) return summary;
        firstError = new Error('Generated summary is empty');
    } catch (error) {
        firstError = error;
    }
    console.warn(
        `[ContextCompactor] Summarizer failed (${firstError instanceof Error ? firstError.message : String(firstError)}); retrying once on a smaller transcript`
    );
    return generateSummaryText(model, smallerRequest());
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 上下文压缩器切割边界未验证尾部内容 | `findWithinTurnPartSplit` 只基于 token 预算选择边界 |
| 单轮多行消息缺少行边界切割 | 压缩器未处理同一轮内多个助手行的起始位置 |
| 发送/清洗链路未过滤空内容助手消息 | `normalizeMessagesForConversion`、`sanitizeModelMessages` 和 prompt 循环缺少最后防线 |
| 压缩视图可能生成空尾助手行 | `buildEffectiveMessages` 只检查整行折叠，未检查剩余部分内容 |
| 摘要器失败导致压缩失败 | `compactContext` 直接调用 `generateSummaryText`，没有重试或降级 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b4ca51dc` | fix(chat): 在发送时、模型消息清洗时、自动续写/引导 prompt 循环中丢弃空内容助手消息；压缩视图跳过 live tail 为空的助手行 |
| `47bf9db2` | fix(compaction): 压缩器切割边界不生成空尾部；单轮多行支持行级切割；摘要器失败后在减小一半预算的转录本上重试一次 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **对话完全卡死** | 严重 | 一次出现空内容助手消息后，该线程后续所有请求均被上游以 400 拒绝 |
| **用户手动干预** | 高 | 用户必须找到并删除/重新生成坏消息，否则无法恢复对话 |
| **压缩功能不可用** | 高 | 摘要器上游失败时，手动“立即压缩”直接显示原始错误，可能让用户困惑 |
| **线程历史不可信** | 中 | 压缩视图若生成空尾行，会再次触发上游拒绝 |
| **多行回合压缩效果差** | 中 | 同一轮多个助手行无法部分折叠，只能全留或全折，压缩策略不够灵活 |

## 经验教训

### 1. 定义并共享“合法助手消息内容”这一语义

空内容助手消息的判定逻辑散落在压缩器、压缩视图、模型消息清洗器和发送链路中，容易产生不一致。本次修复新增 `assistant-content.ts`，将“这类消息是否可发送”的判断集中在一个模块内，供压缩、视图和清洗复用。

**行动项**: 评审并收编现有类似“内容有效性”的判断，建立统一的内容契约；新增测试覆盖所有发送路径。

### 2. 压缩边界不能只考虑 token 预算，必须验证消息完整性

压缩器的目标不仅是在 token 预算内保留消息，还必须保证保留的每条消息在协议语义上合法。切割完成后，保留的助手消息尾部必须包含至少一个可被上游接受的内容部分（文本、文件或工具步骤）。

**行动项**: 为压缩器添加专门测试，确保任何切割方案都不会生成空壳助手消息；在切割函数中统一调用 `hasAssistantContentParts`。

### 3. 发送链路需要最后一道防线，而不是依赖上游转换

本次问题表明，即使历史消息中已经存在“坏数据”，也应该在发送前被过滤。`sanitizeModelMessages` 和 `normalizeMessagesForConversion` 应承担最后防线职责，丢弃不满足协议的消息，避免单条坏消息卡死整个线程。

**行动项**: 扩大 `sanitizeModelMessages` 的检查范围，覆盖所有可能导致上游拒绝的消息形状；补充带坏消息历史线程的集成测试。

### 4. 对外部服务故障设计降级和重试，而不是快速失败

摘要器上游错误（如 `too_few_groups`）不应该直接暴露给最终用户，也不应该让压缩整体失败。在减小输入规模后重试一次，可以显著提高压缩成功率并改善用户体验。

**行动项**: 审查其他依赖外部 LLM 调用的路径，建立统一的“重试 + 降级”策略；记录重试日志，便于后续分析失败原因。

## 预防措施

### 短期

- [ ] 将 `assistant-content.ts` 中的判定函数应用到所有可能发送助手消息的路径
- [ ] 为 `compactContext` 和 `findWithinTurnPartSplit` 添加“空尾部”回归测试
- [ ] 为 `sanitizeModelMessages` 添加空内容助手消息测试
- [ ] 为摘要器重试逻辑添加单元测试，覆盖成功、失败后成功、两次失败三种场景

### 长期

- [ ] 建立统一的消息合法性校验层，所有发送给供应商的消息在出口处强制通过该校验
- [ ] 完善压缩器状态机，将“内容完整性”作为切割边界选择的一等约束
- [ ] 为历史线程提供自动修复工具：检测并移除空内容助手消息，无需用户手动删除或重新生成
- [ ] 增加端到端测试，覆盖“存在历史空壳消息的线程可继续发送”和“压缩后不生成空壳消息”场景

## 相关文档

- `electron/assistant-content.ts` - 空内容助手消息的核心判定与过滤逻辑
- `electron/assistant-content.test.ts` - 判定与过滤逻辑的单元测试
- `electron/context-compactor.ts` - 压缩器边界选择、行级切割与摘要器重试逻辑
- `electron/context-compactor.test.ts` - 压缩器回归测试
- `electron/compaction-view.ts` - 压缩视图构建有效消息时跳过空尾行
- `electron/compaction-view.test.ts` - 压缩视图回归测试
- `electron/modelMessageSanitizer.ts` - 模型消息最后防线清洗
- `electron/modelMessageSanitizer.test.ts` - 模型消息清洗测试
- `electron/server.ts` - 发送链路 `normalizeMessagesForConversion` 清理空内容助手消息