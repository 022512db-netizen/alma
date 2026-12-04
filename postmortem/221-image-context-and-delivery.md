# Postmortem: 代理图像处理与上下文压缩修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-221 |
| **严重级别** | P1 - 严重 (核心功能不可用/上下文溢出) |
| **影响范围** | 所有使用图像密集 Agent 工作流的用户（Read/Screenshot/Presentation 工具），以及使用 DeepSeek 视觉模型的用户 |
| **发生时间** | 2026-09-11 01:26 ~ 01:37 |
| **持续时间** | 约 11 分钟（修复提交窗口；问题可能已潜伏更久） |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故包含两类相互关联但根因不同的故障：

1. **图像密集轮次上下文溢出**  
   在用户使用 Presentation、Read 等工具执行多步图像工作流时，例如生成并审阅幻灯片，Agent 会在同一个用户轮次内多次调用 Read 读取图片。每次 Read 都会返回 PNG base64 内联图片，导致该轮消息的 token 快速膨胀。旧的上下文压缩器存在以下问题：
   - 使用非线上安全（wire-safe）的 token 估算方式，严重低估 base64 在内联 JSON 中的实际长度；
   - 不会在单个活跃轮次内部进行拆分，认为一个用户轮次是不可再压缩的最小单元；
   - 即使压缩完成后，也没有最终预算护栏来移除仍然超限的内联图片；
   - 当摘要模型失败时，旧的压缩逻辑直接返回 `null`，调用方误以为无需压缩，继续使用超限上下文，导致下一次 provider 请求被拒绝。

2. **DeepSeek 视觉模型无法收到图片**  
   DeepSeek 视觉模型（如 `deepseek-flash`、`deepseek-v4-flash-vision-exp`）虽然被标记为 `vision: true`，但在模型构建路径中仍可能使用 `@ai-sdk/deepseek` 的 Chat Completions 适配器或 OpenAI-compatible Chat 适配器。该路径会把工具返回的结构化图片结果序列化为 JSON 文本，或在转换时丢弃图片文件部分。结果是模型实际没有收到 `input_image`，无法“看到” Read 返回的图片，出现视觉任务误判、重复读取、错误回答等问题。

这两个故障叠加后，用户在进行图像重度 Agent 工作流时会遇到任务中断、上下文溢出、视觉信息丢失等严重问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-11 01:26:48 | 修复图像重度轮次的安全压缩：引入 mid-turn 拆分与 wire-safe token 估算 | `e4374568` |
| 2026-09-11 01:26:50 | 修复 DeepSeek 视觉模型图片投递：视觉模型改用 Responses 端点 | `d24f8cf1` |
| 2026-09-11 01:37:58 | 强制 mid-turn 图像上下文预算：移除超限内联图片并添加摘要失败降级 | `685d71fc` |

## 根因分析

### 问题 1: DeepSeek 视觉模型使用了不支持结构化图像输出的 Chat Completions 传输

**文件**: `electron/ai-model.ts`、`electron/server.ts`、`electron/deepseek-language-model.ts`

**问题**  
DeepSeek 的 Chat 适配器在转换 `tool-result` 时会把图片内容序列化为 JSON 文本，导致图像数据无法作为 `input_image` 传给视觉模型。此前虽然检测了 `caps.vision`，但仍然使用了 OpenAI-compatible Chat Completions 路径。DeepSeek 的 Responses 端点才支持在 `function_call_output` 中携带 `input_image`，而 `@ai-sdk/openai` 的 Responses 适配器能保留这一结构。

```typescript
// 问题代码 - ai-model.ts
case 'deepseek': {
    const caps = await resolveModelCapabilities(provider.id, modelId).catch(() => null);
    if (caps?.vision) {
        const deepseekVision = createOpenAICompatible({
            name: 'deepseek',
            apiKey: provider.apiKey ?? '',
            baseURL: provider.baseURL || 'https://api.deepseek.com',
            fetch: openaiNetworkFetch,
        });
        return deepseekVision(modelId);
    }
    const deepseek = createDeepSeek({
        apiKey: provider.apiKey,
        baseURL: provider.baseURL || undefined,
        fetch: openaiNetworkFetch,
    });
    return deepseek(modelId);
}
```

**修复**  
新增 `deepseek-language-model.ts`，根据模型是否支持视觉决定传输层：视觉模型使用 `createOpenAI` 的 Responses 端点；纯文本模型保持原生 DeepSeek Chat 适配器。

```typescript
// 修复代码 - deepseek-language-model.ts
if (vision) {
    const responses = createOpenAI({
        apiKey: provider.apiKey,
        baseURL: provider.baseURL || 'https://api.deepseek.com',
        fetch,
    });
    return responses.responses(modelId);
}

const deepseek = createDeepSeek({
    apiKey: provider.apiKey,
    baseURL: provider.baseURL || undefined,
    fetch,
});
return deepseek(modelId);
```

同时在 `ai-model.ts` 和 `server.ts` 中统一走 `createDeepSeekLanguageModel`，并为 DeepSeek 视觉模型强制使用 stateless Responses 策略：

```typescript
// ai-model.ts
const caps = await resolveModelCapabilities(provider.id, modelId).catch(() => null);
return createDeepSeekLanguageModel({
    provider,
    modelId,
    vision: caps?.vision === true,
    fetch: openaiNetworkFetch,
});
```

```typescript
// server.ts - 确保视觉模型不会被 store=true 覆盖为有状态策略
if (deepSeekVisionEnabled) {
    providerOptions.openai = {
        ...(providerOptions.openai || {}),
        store: false,
    };
}
```

### 问题 2: 内联二进制 token 估算与传输格式不一致

**文件**: `electron/context-compactor.ts`

**问题**  
旧估算函数在处理 `tool-result` 时使用 `stringifyWithBinaryPlaceholders` 后按文本估算，在处理 `file`/`image` 部分时使用 `Math.ceil(data.length / 4)`。这个公式近似的是解码后的图块/字节数，而不是 OpenAI-compatible 端点在 JSON 传输中实际按字符计数的 base64 长度。对 base64 图片来说，这会导致估算值远小于线上实际 token 数。

```typescript
// 问题代码
function estimateModelMessageTokens(message: ModelMessage): number {
    ...
    } else if (partAny.type === 'tool-result') {
        const payload = partAny.output ?? partAny.result;
        const text = typeof payload === 'string' ? payload : stringifyWithBinaryPlaceholders(payload ?? '');
        total += estimateTokensFromText(text) + 8;
    } else if (partAny.type === 'image' || partAny.type === 'file') {
        const data = typeof partAny.image === 'string' ? partAny.image : typeof partAny.data === 'string' ? partAny.data : '';
        total += Math.ceil(data.length / 4) || 100;
    }
    ...
}
```

**修复**  
新增 `wireSafeBinary` 模式，并显式计算内联 base64 属性长度。工具结果中的二进制字段会被识别并按实际线上字符长度计入 token。

```typescript
// 修复代码
export function estimateModelMessageTokens(message: ModelMessage, wireSafeBinary = false): number {
    ...
        if (wireSafeBinary) {
            total += estimateTokensFromText(stringifyWithBinaryPlaceholders(payload ?? ''));
            total += estimateInlineBinaryTokens(payload);
        } else {
            const text = typeof payload === 'string' ? payload : stringifyWithBinaryPlaceholders(payload ?? '');
            total += estimateTokensFromText(text);
        }
        total += 8;
    ...
        total += (wireSafeBinary ? data.length : Math.ceil(data.length / 4)) || 100;
    ...
}
```

新增二进制识别：

```typescript
function estimateInlineBinaryTokens(value: unknown, key = '', seen = new Set<object>()): number {
    if (typeof value === 'string') {
        if (value.length <= 4_000) return 0;
        const binaryKey = key === 'image_base64' || key === 'audio_base64' || key === 'file_base64' || key === 'blob' || key === 'binary' || key === 'data';
        return binaryKey && /^[A-Za-z0-9+/=\-_]+$/.test(value.slice(0, 256)) ? value.length : 0;
    }
    ...
}
```

同时，`sanitizeModelMessagesForCompactionOutput` 不再把 AI SDK v7 的结构化输出（如 `{ type: 'content', value: [...] }`）直接 `JSON.stringify` 成文本。`JSON.stringify` 会把 base64 图片变成普通字符串，进一步放大了上下文占用。

```typescript
// 问题代码
if (rawResult !== undefined && rawResult !== null && typeof rawResult !== 'string') {
    const serializedResult = JSON.stringify(rawResult);
    ...
}
```

```typescript
// 修复代码
if ('output' in partAny && typeof rawResult.type === 'string') {
    return partAny;
}
const serializedResult = stringifyWithBinaryPlaceholders(rawResult);
```

### 问题 3: 单轮内的已完成工具步骤不会被压缩

**文件**: `electron/context-compactor.ts`

**问题**  
旧压缩策略以“用户轮次”为边界，通过 `budgetAwareKeepIndex` 保留最近 N 轮。对于一个用户消息触发的大量连续工具调用（assistant tool-call → tool result → assistant tool-call → ...），这些消息属于同一个轮次，旧的压缩器不会在其中进行拆分。因此即使单轮内有 8 次 Read 图片、上下文超过 110 万 token，压缩器也不会压缩中间已完成的工具步骤。

```typescript
// 问题代码
const keepStartIndex = budgetAwareKeepIndex(
    messages,
    Math.max(keepRecentMessages, 1),
    targetTokenLimit,
    estimateModelMessageTokens
);
```

**修复**  
加入“轮内拆分”（`splitWithinTurn`）逻辑。当保留尾部仍超过安全预算时，从最新的 assistant 工具调用边界开始向前扫描，找到一个使尾部 token 不超过预算的起始位置。这样可以压缩当前活跃轮次中已完成的工具步骤，同时避免从孤立的 tool result 开始。

```typescript
// 修复代码
let keepStartIndex = budgetAwareKeepIndex(messages, Math.max(keepRecentMessages, 1), targetTokenLimit, estimate);
let splitWithinTurn = false;

const keptTokens = messages.slice(keepStartIndex).reduce((sum, message) => sum + estimate(message), 0);
if (keptTokens > keptBudget) {
    const lastTurnIndex = getKeepIndexByTurns(messages, 1);
    const candidateStart = Math.max(keepStartIndex, lastTurnIndex);
    let bestIndex = -1;
    for (let i = candidateStart + 1; i < messages.length; i++) {
        if (messages[i].role !== 'assistant') continue;
        const tailTokens = messages.slice(i).reduce((sum, message) => sum + estimate(message), 0);
        bestIndex = i;
        if (tailTokens <= keptBudget) break;
    }
    if (bestIndex > keepStartIndex) {
        keepStartIndex = bestIndex;
        splitWithinTurn = true;
    }
}
```

### 问题 4: 压缩后仍无最终预算护栏，摘要失败时直接放行超限请求

**文件**: `electron/context-compactor.ts`

**问题**  
即使完成了摘要和消息保留，旧的压缩结果也不保证最终消息数组一定低于目标预算。更严重的是，如果摘要模型失败，压缩器直接返回 `null`，上层会认为“无需压缩”，继续使用原始超限消息发起下一次请求，最终被 provider 拒绝。

```typescript
// 问题代码
const compactedMessages = [summaryMessage, continuationMessage, ...sanitizeModelMessagesForCompactionOutput(messagesToKeep)];
...
} catch (error) {
    const errorMessage = error instanceof Error ? error.message : 'Unknown error during compaction';
    console.error('[ContextCompactor] ModelMessage compaction failed:', errorMessage);
    onProgress?.('error', `Compaction failed: ${errorMessage}`);
    return null;
}
```

**修复**  
新增 `fitToolResultImagesToBudget`，作为最终的可用性护栏。如果压缩结果仍然超限，它会从最旧的消息开始，逐个移除 tool result 中的内联图片，并替换为明确的文本提示。图片文本结果和 tool-call 元数据保留，模型仍能从文本提示中知道如何恢复视觉细节。

```typescript
// 修复代码
function fitToolResultImagesToBudget(
    messages: ModelMessage[],
    targetTokenLimit: number,
    estimate: (message: ModelMessage) => number
): { messages: ModelMessage[]; omittedImages: number } {
    const fitted = sanitizeModelMessagesForCompactionOutput(messages);
    let total = fitted.reduce((sum, message) => sum + estimate(message), 0);
    if (total <= targetTokenLimit) return { messages: fitted, omittedImages: 0 };
    ...
}
```

摘要失败时不再返回 `null` 放行超限请求，而是采用确定性降级策略：移除较旧消息、保留最新目标和尾部上下文，并再次调用图片预算护栏。

```typescript
// 修复代码
} catch (error) {
    const errorMessage = error instanceof Error ? error.message : 'Unknown error during compaction';
    console.error('[ContextCompactor] ModelMessage compaction failed:', errorMessage);
    onProgress?.('error', `AI summary failed; applying deterministic safety fallback: ${errorMessage}`);

    const fallbackSummary =
        'Automatic AI summarization failed while the context was over its safe limit. Earlier messages and completed tool steps were removed so the active task could continue.';
    const fitted = fitToolResultImagesToBudget(
        [createSummaryModelMessage(fallbackSummary), createContinuationModelMessage(latestObjective), ...messagesToKeep],
        targetTokenLimit,
        estimate
    );
    const compactedTokenCount = fitted.messages.reduce((sum, message) => sum + estimate(message), 0);
    if (compactedTokenCount >= originalTokenCount) {
        return null;
    }
    return {
        messages: fitted.messages,
        compactedCount: messagesToCompact.length,
        summary: fallbackSummary,
        originalTokenCount,
        compactedTokenCount,
        splitWithinTurn,
    };
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e4374568` | 修复图像重度 Agent 轮次的安全压缩：新增 mid-turn split、wire-safe token 估算、结构化输出保留 |
| `d24f8cf1` | 修复 DeepSeek 视觉模型图片投递：视觉模型使用 Responses 端点，保留 `input_image`，并强制 stateless 策略 |
| `685d71fc` | 强制 mid-turn 图像上下文预算：移除超限内联图片，摘要模型失败时执行确定性安全降级 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **任务中断** | 严重 | 图像密集轮次压缩不充分，下一次 provider 请求被 token 超限拒绝 |
| **视觉信息丢失** | 严重 | DeepSeek 视觉模型无法收到 Read 返回的图片，导致错误回答或反复读图 |
| **上下文膨胀** | 高 | base64 内联图片被低估或错误字符串化，压缩边界失真，费用与延迟增加 |
| **降级失败** | 高 | 摘要模型失败时返回 `null`，上层继续使用超限上下文，无恢复路径 |
| **用户困惑** | 中 | PPT 审阅、图片理解等长流程在看似成功读取图片后仍失败 |

## 经验教训

### 1. 视觉能力不能只看“是否启用”，必须验证实际传输结构

`resolveModelCapabilities` 返回 `vision: true` 只表示模型具备视觉能力，并不代表 SDK 适配器会把 Read 返回的图片正确发送为 `input_image`。Chat Completions 和 Responses 对工具结果的图片处理方式不同，视觉模型必须走能保留结构化 `input_image` 的路径。

**行动项**: 为每个视觉提供商添加请求捕获测试，在测试中断言图片最终以 `input_image` 或 `image_url` 到达 provider，而不是 JSON 字符串。

### 2. Token 估算必须与传输格式一致

对 OpenAI-compatible 端点，base64 图片在 JSON 请求中按字符传输和计费。使用解码图块的近似值会系统性地低估上下文，使压缩决策建立在错误的预算边界上。

**行动项**: 所有上下文压缩预算计算统一使用 wire-safe 模式或 provider-specific 估算器，并覆盖 Read、Screenshot、Presentation 等图像工具的 token 测试。

### 3. Agent 单轮可以无限膨胀，压缩器必须支持“轮内拆分”

传统 turn-level compaction 假设用户消息是天然边界，但 Agent 在一个用户轮次内可以连续多次调用工具。轮内拆分应以 assistant tool-call 为边界，绝不能从孤立的 tool result 开始，以保持消息序列合法性。

**行动项**: 为 mid-turn compaction 增加集成测试，覆盖长工具调用链、多张 Read 图片、以及 `splitWithinTurn` 场景。

### 4. 降级路径不能返回无法使用的结果

当摘要模型失败时，返回 `null` 会导致上层继续使用超限请求。安全降级必须保证压缩后的 token 数小于原始 token 数，否则应视为硬错误并阻止请求继续。

**行动项**: 在压缩器失败路径中加入最终预算断言，确保 `compactedTokenCount < originalTokenCount` 作为返回条件之一。

## 预防措施

### 短期

- [ ] 为 Read、Screenshot、Presentation 等图像工具添加 wire-safe token 预算测试
- [ ] 为 DeepSeek 视觉模型添加请求体断言测试，验证 `input_image` 未被丢弃
- [ ] 手动回归 PPT 多轮 Read 工作流，监控压缩前后 token 数
- [ ] 审查其他 OpenAI-compatible provider 的 Chat 适配器是否存在类似图片丢弃问题

### 长期

- [ ] 建立统一的 provider-specific wire token estimator，供 compactor 与 prompt builder 共用
- [ ] 将 mid-turn compaction 抽象为可复用策略，覆盖所有 Agent 工具循环场景
- [ ] 在 CI 中加入 E2E 测试：图像工具链 + 摘要模型失败 + DeepSeek 视觉模型三场景组合
- [ ] 增加运行时告警：当单轮 tool result 二进制超过阈值，或准备请求仍超过 provider limit 时发出告警

## 相关文档

- `electron/context-compactor.ts` - 上下文压缩核心：token 估算、轮内拆分、图片预算护栏
- `electron/context-compactor.test.ts` - 上下文压缩单元测试
- `electron/midTurnCompaction.integration.test.ts` - mid-turn 图像压缩集成测试
- `electron/native-context-management.ts` - 原生上下文管理
- `electron/native-context-management.test.ts` - 原生上下文管理测试
- `electron/ai-model.ts` - DeepSeek 模型构建与 stateless provider options
- `electron/ai-model.stateless.test.ts` - DeepSeek 视觉 stateless 策略测试
- `electron/deepseek-language-model.ts` - DeepSeek 文本/视觉模型传输选择
- `electron/deepseek-language-model.test.ts` - DeepSeek 语言模型图片投递测试
- `electron/server.ts` - 服务端模型构建、DeepSeek 视觉 providerOptions、store=false 强制逻辑
- `electron/tools/read.ts` - Read 工具图像输出逻辑
- `electron/tools/readImageBudget.test.ts` - Read 图像预算测试
- `electron/tools/presentation.ts` - Presentation 工具图像工作流
- `electron/skills/bundled/presentations/SKILL.md` - Presentation 技能说明与图像处理约束更新