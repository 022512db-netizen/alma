# Postmortem: Copilot 生成失败错误处理与可观测性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-107 |
| **严重级别** | P1 - 高严重（核心功能失败且错误信息不可诊断） |
| **影响范围** | 所有使用 Copilot Provider 进行生成的用户，尤其是使用 GPT-5+、Claude、Vision/Agent 场景以及依赖流式输出的会话 |
| **发生时间** | 2026-04-10 16:20 ~ 2026-04-10 16:35 |
| **持续时间** | 约 15 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Copilot Provider 在生成链路中存在一组相互叠加的问题，导致用户在请求失败时无法看到真实错误，只能收到泛化的提示；同时，针对 Copilot 的流式协议兼容实现与 `@ai-sdk/openai` 的默认假设不一致，进一步引发空流、错误重试、模型路由错误及参数/header 不兼容等问题。

从用户角度看，事故主要表现为：发送消息后生成直接失败、前端展示“Invalid message format”等与真实故障无关的错误文案、某些模型反复重试但始终失败、GPT-5+ 模型在 Responses API 下流事件解析异常、Claude 经 Copilot 转发时缺少必要 header、Copilot GPT 模型因为额外参数导致请求不兼容。这不仅影响了 Copilot 的可用性，也严重削弱了故障排查效率和系统可观测性，使一线支持和开发人员难以快速定位问题根因。

本次修复并非单点 bug 修补，而是一次针对 Copilot 兼容层的系统性纠偏：先修复“错误被掩盖”的可观测性问题，再用定制 Copilot SDK 取代错误假设较多的通用 OpenAI Provider，最后补齐与 opencode 实现之间剩余的参数、header 和模型加载逻辑差异。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-10 16:20 | 修复生成失败时展示真实错误，避免 generic message 掩盖根因 | `bb6b5324` |
| 2026-04-10 16:21 | 用自定义 Copilot SDK 替换 `@ai-sdk/openai`，重建 Copilot Chat/Responses 兼容层 | `ea29e4bf` |
| 2026-04-10 16:35 | 补齐与 opencode 的剩余差异：参数裁剪、Claude header、模型 fallback | `1fbd5ffd` |

## 根因分析

### 核心问题：将“类 OpenAI”错误地等同于“兼容 OpenAI”

本次事故的根本原因，不是单一实现错误，而是**架构层面对 Copilot 协议兼容性的错误假设**：

1. 系统最初依赖 `@ai-sdk/openai` 作为 Copilot 的底层 Provider；
2. 该 Provider 假设上游严格遵循标准 OpenAI Chat Completions / Responses API 的事件生命周期和字段约定；
3. 实际上，Copilot 在多个关键点上偏离标准：
   - Responses API 流事件不完整或顺序异常；
   - 缺少标准字段（如 `output_index`）；
   - 部分模型使用额外字段如 `reasoning_text`、`reasoning_opaque`；
   - 某些模型/路由对参数和 header 有特殊要求；
4. 为了兼容这些偏差，系统逐步在网络层和流修复层叠加 patch；
5. patch 叠加后，错误处理、流解析、模型选择和参数生成之间出现连锁效应，最终导致：
   - 真实错误被覆盖；
   - 空流被误判为通用流故障；
   - 模型请求进入错误 API 路径；
   - 某些模型因 header/参数不匹配而失败。

换言之，事故本质是：**错误的抽象边界 + 过度依赖通用 Provider + 缺少针对 Copilot 协议的专用实现**。

---

### 问题 1: WebSocket 错误处理使用硬编码文案，掩盖真实失败原因

**文件**: `electron/server.ts`

**问题**：生成失败时，后端通过 WebSocket 向前端发送错误事件，但错误内容被硬编码为通用文案（提交说明中明确指出此前使用了固定的 `"Invalid message format"`）。这导致前端无法展示真实的 provider 返回信息，例如鉴权失败、参数不兼容、流解析异常、模型不支持等。结果是：

- 用户看到的错误与实际故障不符；
- 支持和研发无法根据前端报错快速定位根因；
- 相同的“假错误”覆盖了多种真实故障；
- 可观测性极差，误导排障方向。

```typescript
// 问题代码
// WebSocket 错误处理返回硬编码的通用错误文案
"Invalid message format"
```

**修复**：将错误处理改为透传真实 provider / runtime 错误信息，确保前端显示实际失败原因，而不是统一伪装成消息格式错误。这样可以显著提升可观测性，并减少误判与无效排查。

```typescript
// 修复代码
// Replace hardcoded "Invalid message format" with actual error message in
// WebSocket error handler so frontend displays useful diagnostics
```

---

### 问题 2: `messageStorageId` 在 `try` 块内声明，异常路径触发 `ReferenceError`

**文件**: `electron/server.ts`

**问题**：在生成流程中，`messageStorageId` 的声明位置位于 `try` 块内部。如果 provider 解析、模型加载或前置准备阶段抛错，在 `catch` 或后续错误处理逻辑中访问该变量时，会因为作用域问题导致新的 `ReferenceError`。这会产生两个严重后果：

1. **原始错误被二次异常覆盖**，日志和前端只能看到 `ReferenceError`；
2. 错误上下文丢失，导致故障定位更加困难。

这是典型的“错误处理代码本身不可靠”问题，即主错误发生后，恢复/上报链路再次失败。

```typescript
// 问题代码
try {
    const messageStorageId = ...
    // provider resolution / generation logic
} catch (error) {
    // 在异常早于声明时访问 messageStorageId，可能触发 ReferenceError
}
```

**修复**：将 `messageStorageId` 的声明提升到 `try` 之前，保证任何异常路径下该变量都可安全访问，避免错误上报链路再次失败。

```typescript
// 修复代码
// Hoist messageStorageId declaration before try block to fix ReferenceError
// when errors occur during provider resolution
let messageStorageId;
try {
    // provider resolution / generation logic
} catch (error) {
    // safe access
}
```

---

### 问题 3: 空流场景下丢弃 provider 原始错误，错误地抛出通用 `LLM_EMPTY_STREAM`

**文件**: `electron/server.ts`

**问题**：当上游流式返回为空时，系统统一抛出通用错误 `LLM_EMPTY_STREAM`。但在 Copilot 场景中，空流经常不是“真的没有内容”，而是上游已经产生了更具体的 provider 错误，只是由于流解析或事件生命周期不匹配，没有形成可消费的数据块。

如果此时仍抛出 `LLM_EMPTY_STREAM`，会带来三类问题：

- **真实 provider 错误被覆盖**；
- 调度层可能把该错误当成可重试的通用故障，触发**无意义重试**；
- 用户与日志都看不到真实失败原因。

```typescript
// 问题代码
if (streamIsEmpty) {
    throw new Error('LLM_EMPTY_STREAM');
}
```

**修复**：当检测到流为空但此前已捕获 provider 错误时，优先抛出真实错误，而不是统一改写为 `LLM_EMPTY_STREAM`。这能避免 pointless retries，并保留真正的失败原因。

```typescript
// 修复代码
if (streamIsEmpty && capturedProviderError) {
    throw capturedProviderError;
}
if (streamIsEmpty) {
    throw new Error('LLM_EMPTY_STREAM');
}
```

---

### 问题 4: 使用 `@ai-sdk/openai` 处理 Copilot，建立在错误的协议兼容假设上

**文件**:  
- `electron/copilot-sdk/chat/openai-compatible-chat-language-model.ts`  
- `electron/copilot-sdk/responses/openai-responses-language-model.ts`  
- `electron/network.ts`  
- `electron/server.ts`

**问题**：系统原先通过 `@ai-sdk/openai` 适配 Copilot，并在网络层通过 `createOpenAIStreamFixTransform` 打大量补丁来修正流式事件。然而 commit 说明明确指出，Copilot 并不遵守标准 OpenAI Responses API 语义，例如：

- 缺少 `output_index`
- 输出 item 粒度是 per-token，而非标准 item lifecycle
- event lifecycle malformed
- Chat Completions 下存在 `reasoning_text` / `reasoning_opaque`
- GPT-5+ 需要走 Responses API，其他模型未必如此

这意味着系统一直在一个错误前提上进行增量 patch。随着 patch 数量增加，流处理变得脆弱且难以推理，任何新增模型或事件类型都可能引发新的解析失败。

```typescript
// 问题代码
// 依赖 @ai-sdk/openai 的标准行为假设
// 并通过 createOpenAIStreamFixTransform 持续修补 Copilot 特例
createOpenAI(...)
createOpenAIStreamFixTransform(...)
```

**修复**：直接引入并使用为 Copilot 定制的 SDK（从 opencode 移植），替代通用 OpenAI Provider。该 SDK 原生支持：

- Copilot Chat Completions
- Copilot Responses API
- `reasoning_text`
- `reasoning_opaque`
- Copilot 特有的流式事件解析

同时移除网络层中的 Copilot 专用流修补逻辑，让协议适配职责回归 Provider 层，而不是散落在网络中间层。

```typescript
// 修复代码
// refactor: replace @ai-sdk/openai with custom Copilot SDK ported from opencode
// Use networkFetch (bypass stream fix transform) since SDK handles streams
// Route GPT-5+ (except gpt-5-mini) to Responses API, others to Chat Completions
// Remove all Copilot-specific patches from createOpenAIStreamFixTransform
```

---

### 问题 5: Copilot Chat 消息转换缺少专用结构支持，导致高级能力映射不完整

**文件**: `electron/copilot-sdk/chat/convert-to-openai-compatible-chat-messages.ts`

**问题**：通用消息转换逻辑无法正确表达 Copilot/兼容 OpenAI Chat 的若干扩展语义，特别是：

- assistant reasoning 相关字段；
- tool call 的 provider metadata；
- user 图片输入的 `image_url` 格式；
- tool 消息中不同输出类型的稳定映射。

这会导致请求虽然“发出去了”，但发送给 Copilot 的 payload 在语义上不完整，进而造成模型拒绝、忽略上下文，或者下游解析行为异常。

```typescript
// 问题代码
// 原先依赖通用 OpenAI provider 的默认消息转换
// 无法完整表达 reasoning_text / reasoning_opaque / Copilot provider metadata
```

**修复**：新增专用转换逻辑，显式处理 system / user / assistant / tool 四类消息，并映射 Copilot 特有字段。

```typescript
// 修复代码
export function convertToOpenAICompatibleChatMessages(prompt: LanguageModelV3Prompt): OpenAICompatibleChatPrompt {
    const messages: OpenAICompatibleChatPrompt = [];
    for (const { role, content, ...message } of prompt) {
        const metadata = getOpenAIMetadata({ ...message });
        switch (role) {
            case 'system': {
                messages.push({
                    role: 'system',
                    content: content,
                    ...metadata,
                });
                break;
            }
            case 'assistant': {
                let text = '';
                let reasoningText: string | undefined;
                let reasoningOpaque: string | undefined;
                const toolCalls: Array<{
                    id: string;
                    type: 'function';
                    function: { name: string; arguments: string };
                }> = [];
                // ...
                messages.push({
                    role: 'assistant',
                    content: text || null,
                    tool_calls: toolCalls.length > 0 ? toolCalls : undefined,
                    reasoning_text: reasoningOpaque ? reasoningText : undefined,
                    reasoning_opaque: reasoningOpaque,
                    ...metadata,
                });
                break;
            }
        }
    }
    return messages;
}
```

---

### 问题 6: GPT-5+ 与非 GPT-5 模型的 API 路由错误，且缺少 loader fallback

**文件**: `electron/server.ts`

**问题**：Copilot 下不同模型需要走不同 API：

- GPT-5+（除 `gpt-5-mini`）应优先走 Responses API；
- 其他模型更适合走 Chat Completions；
- 某些 SDK 实例可能没有显式暴露 `chat` / `responses`，此时应 fallback 到 `languageModel()` 风格加载。

如果没有这层区分，模型可能被发送到错误的 API 端点，导致：
- 请求参数不匹配；
- 流事件结构与解析器不匹配；
- 直接 4xx/5xx；
- 生成失败且错误表现不稳定。

```typescript
// 问题代码
model = shouldUseResponses ? copilot.responses(modelId) : copilot.chat(modelId);
```

**修复**：增加基于模型名的 API 路由逻辑，并在 `chat` / `responses` 不可用时回退到通用 `copilot(modelId)` 加载方式。

```typescript
// 修复代码
const shouldUseResponses = (() => {
    const match = /^gpt-(\d+)/.exec(modelId);
    if (!match) return false;
    return Number(match[1]) >= 5 && !modelId.startsWith('gpt-5-mini');
})();

if (!copilot.responses || !copilot.chat) {
    model = copilot(modelId);
} else {
    model = shouldUseResponses ? copilot.responses(modelId) : copilot.chat(modelId);
}
```

---

### 问题 7: Copilot GPT 模型错误携带 `maxOutputTokens`，导致请求兼容性问题

**文件**: `electron/server.ts`

**问题**：系统会依据 provider 能力或模型能力覆盖，自动设置 `maxOutputTokens`。但 Copilot 的 GPT 模型不应携带该参数，这一点与 opencode 的 `chat.params` hook 行为一致。继续下发该参数会导致：

- 请求被 Copilot 拒绝或忽略；
- 不同模型行为不一致；
- 参数层面的“隐性兼容问题”难以从 UI 直接看出。

```typescript
// 问题代码
const maxOutputTokens = shouldSetMaxOutputTokens ? mergedModelCapabilities?.maxOutputTokens : undefined;
```

**修复**：对 `provider.type === 'copilot' && modelId.includes('gpt')` 的场景显式移除 `maxOutputTokens`。

```typescript
// 修复代码
let maxOutputTokens = shouldSetMaxOutputTokens ? mergedModelCapabilities?.maxOutputTokens : undefined;

// Match opencode copilot.ts chat.params hook: omit maxOutputTokens for Copilot GPT models
if (provider?.type === 'copilot' && modelId.includes('gpt')) {
    maxOutputTokens = undefined;
}
```

---

### 问题 8: Copilot 下 Claude 模型缺少 `anthropic-beta` header，导致能力协商失败

**文件**: `electron/copilot-service.ts`

**问题**：当通过 Copilot 调用 Claude 模型时，缺少必要的 `anthropic-beta` header。对于依赖该 beta 协议能力的 Claude 路由，这会造成：

- 某些能力不可用；
- 请求在上游被拒绝；
- 结果表现为生成失败或行为异常。

```typescript
// 问题代码
let isVision = false;
let isAgent = false;

if (isVision) {
    headers.set('Copilot-Vision-Request', 'true');
}

return baseFetch(input, { ...init, headers });
```

**修复**：在解析 body 后提取 `modelName`，对包含 `claude` 的模型增加 `anthropic-beta` header。

```typescript
// 修复代码
let isVision = false;
let isAgent = false;
let modelName = '';

if (init?.body) {
    try {
        const bodyStr = typeof init.body === 'string' ? init.body : String(init.body);
        const body = JSON.parse(bodyStr);
        modelName = body.model || '';
        // ...
    } catch {}
}

if (isVision) {
    headers.set('Copilot-Vision-Request', 'true');
}
// Add anthropic-beta header for Claude models on Copilot
if (modelName.includes('claude')) {
    headers.set('anthropic-beta', 'interleaved-thinking-2025-05-14');
}

return baseFetch(input, { ...init, headers });
```

---

### 问题 9: 流修复逻辑分散在网络层，导致职责错位和维护成本失控

**文件**: `electron/network.ts`

**问题**：Copilot 的特殊流事件被修复在 `network.ts` 的 transform 层，而不是收敛在 provider/sdk 内部。这样会带来明显的架构问题：

- 协议细节泄漏到网络基础设施层；
- 任何 Copilot 特例都要污染通用网络代码；
- 不同 provider 的逻辑耦合在同一 transform 中；
- patch 越多，测试矩阵越复杂。

commit `bb6b5324` 与 `ea29e4bf` 都明确提到：需要“clean up network.ts stream fix transform for Copilot”以及“bypass stream fix transform since SDK handles streams”。

```typescript
// 问题代码
// 在 network.ts 中为 Copilot 添加 createOpenAIStreamFixTransform 的专用补丁
createOpenAIStreamFixTransform(...)
```

**修复**：将 Copilot 流协议处理迁移到 `electron/copilot-sdk/` 中，由专用 SDK 负责流解析，网络层仅保留通用 fetch 职责。

```typescript
// 修复代码
// Use networkFetch (bypass stream fix transform) since SDK handles streams
```

## 修复方案

### 1. 恢复真实错误透传，提升可观测性

将所有生成失败路径改为优先传递原始 provider 错误，而非统一包装成通用错误。包括：

- WebSocket 错误事件展示真实 message；
- 空流时优先抛出捕获到的 provider 错误；
- 避免错误处理链中出现新的 `ReferenceError`。

### 2. 用专用 Copilot SDK 替代通用 OpenAI Provider

新增 `electron/copilot-sdk/`，并以此承接：

- Chat Completions 兼容转换；
- Responses API 兼容转换；
- finish reason 映射；
- metadata 提取；
- tool prepare；
- Copilot 特有 reasoning 字段支持。

这使得 Copilot 成为“显式支持的 provider”，而不是“勉强模拟成 OpenAI provider”。

### 3. 修正模型路由与参数/header 兼容策略

对不同模型和 provider 采用明确规则：

- GPT-5+（除 `gpt-5-mini`）→ Responses API；
- 其他模型 → Chat Completions；
- `chat/responses` 不可用时 fallback 到 `sdk.languageModel()`；
- Copilot GPT 模型移除 `maxOutputTokens`；
- Copilot Claude 模型增加 `anthropic-beta` header。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `bb6b5324` | fix: show real error details instead of generic messages on generation failure |
| `ea29e4bf` | refactor: replace @ai-sdk/openai with custom Copilot SDK ported from opencode |
| `1fbd5ffd` | fix(copilot): close remaining gaps with opencode's implementation |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **生成失败** | 高 | 使用 Copilot provider 的请求可能直接失败，无法返回模型内容 |
| **错误信息误导** | 高 | 前端展示通用错误而非真实原因，用户与支持团队无法判断实际问题 |
| **无效重试** | 中 | 空流被误判为通用流故障，可能触发没有意义的自动重试 |
| **模型兼容性异常** | 高 | GPT-5+、Claude 等模型在错误 API 路由、参数或 header 下表现异常 |
| **流式输出异常** | 高 | Copilot 非标准流事件导致解析失败、生成中断或响应为空 |
| **排障效率下降** | 中 | 真实 provider 错误被覆盖，日志与用户报错无法对齐 |

## 经验教训

### 1. “兼容 OpenAI”不能等同于“可直接复用 OpenAI Provider”

许多第三方 Provider 只是表面兼容 OpenAI API，但在流事件、字段语义、模型能力和参数约束上存在大量偏差。将其直接接入标准 OpenAI SDK，短期看开发快，长期会积累大量隐蔽兼容债务。

**行动项**: 对所有“OpenAI-compatible” provider 建立兼容性分级清单，明确哪些可以复用通用 provider，哪些必须维护专用 SDK。

### 2. 错误处理链路必须优先保证“真实错误不被覆盖”

本次事故中，最大的体验问题之一并不是“出错”，而是“错误被伪装成另一种错误”。这会极大增加 MTTR，并让支持、QA、研发全部基于错误前提行动。

**行动项**: 建立统一的错误透传规范，禁止在未保留原始 cause 的情况下使用硬编码通用错误覆盖底层异常。

### 3. 协议修补不应长期堆积在网络中间层

网络层适合做通用连接、重试、鉴权、基础日志，不适合承担 provider 协议修复。协议 patch 分散在 transform 中，会让系统逐步失去边界感，后续任何改动都难以验证正确性。

**行动项**: 将 provider 特定的流解析、事件补全、字段修正全部收敛到 provider SDK 内，并为每个 provider 建立独立的流式回归测试。

### 4. 与参考实现保持行为对齐，比“看起来能跑”更重要

本次最终修复中，多项问题都通过对齐 opencode 行为得到解决，例如：
- GPT 模型不传 `maxOutputTokens`
- Claude 追加 `anthropic-beta`
- `chat/responses` 不可用时 fallback

这些都说明“细节行为对齐”对于 provider 兼容性至关重要。

**行动项**: 为关键 provider 维护“行为对齐清单”，在升级或重构后逐项比对参考实现。

## 预防措施

### 短期
- [ ] 为 Copilot provider 增加生成失败用例，覆盖真实错误透传、空流错误、模型路由失败等场景
- [ ] 为 GPT-5+、`gpt-5-mini`、Claude 模型建立最小回归测试矩阵
- [ ] 为 WebSocket 错误事件增加结构化字段，区分用户可见 message 与内部 diagnostic cause
- [ ] 在日志中记录 Copilot 实际使用的 API 路径（chat / responses / fallback）
- [ ] 对 `maxOutputTokens`、`anthropic-beta` 等 provider 特定参数增加调试日志

### 长期
- [ ] 建立统一的 Provider Compatibility Test Harness，验证 Chat、Responses、Tools、Streaming、Errors 五类能力
- [ ] 将 provider 适配从“网络层 patch”重构为“专用 SDK + 明确能力声明”的架构
- [ ] 为所有 provider 建立契约测试，确保真实错误不会被通用包装覆盖
- [ ] 引入端到端流事件录制与回放机制，复现第三方非标准协议行为
- [ ] 制定 Provider 接入规范：模型路由、参数白名单、header 策略、错误透传策略必须显式声明

## 相关文档

- `electron/server.ts` - 生成主链路、错误处理、模型选择与参数设置
- `electron/network.ts` - 网络层流修复逻辑清理点
- `electron/copilot-service.ts` - Copilot 请求封装、header 注入
- `electron/copilot-sdk/README.md` - Copilot 专用 SDK 说明
- `electron/copilot-sdk/index.ts` - Copilot SDK 导出入口
- `electron/copilot-sdk/copilot-provider.ts` - Copilot provider 封装
- `electron/copilot-sdk/openai-compatible-error.ts` - 通用兼容错误结构
- `electron/copilot-sdk/chat/convert-to-openai-compatible-chat-messages.ts` - Chat 消息转换
- `electron/copilot-sdk/chat/get-response-metadata.ts` - 响应 metadata 提取
- `electron/copilot-sdk/chat/map-openai-compatible-finish-reason.ts` - Chat finish reason 映射
- `electron/copilot-sdk/chat/openai-compatible-api-types.ts` - Chat 兼容 API 类型定义
- `electron/copilot-sdk/chat/openai-compatible-chat-language-model.ts` - Chat 语言模型实现
- `electron/copilot-sdk/chat/openai-compatible-chat-options.ts` - Chat 模型选项
- `electron/copilot-sdk/chat/openai-compatible-metadata-extractor.ts` - Chat metadata 提取器
- `electron/copilot-sdk/chat/openai-compatible-prepare-tools.ts` - Chat tool 预处理
- `electron/copilot-sdk/responses/convert-to-openai-responses-input.ts` - Responses 输入转换
- `electron/copilot-sdk/responses/map-openai-responses-finish-reason.ts` - Responses finish reason 映射
- `electron/copilot-sdk/responses/openai-config.ts` - Responses 配置
- `electron/copilot-sdk/responses/openai-error.ts` - Responses 错误处理
- `electron/copilot-sdk/responses/openai-responses-api-types.ts` - Responses API 类型
- `electron/copilot-sdk/responses/openai-responses-language-model.ts` - Responses 语言模型实现
- `electron/copilot-sdk/responses/openai-responses-prepare-tools.ts` - Responses tool 预处理
- `electron/copilot-sdk/responses/openai-responses-settings.ts` - Responses 配置项
- `electron/copilot-sdk/responses/tool/code-interpreter.ts` - Code Interpreter 工具定义
- `electron/copilot-sdk/responses/tool/file-search.ts` - File Search 工具定义
- `electron/copilot-sdk/responses/tool/image-generation.ts` - Image Generation 工具定义
- `electron/copilot-sdk/responses/tool/local-shell.ts` - Local Shell 工具定义
- `electron/copilot-sdk/responses/tool/web-search-preview.ts` - Web Search Preview 工具定义
- `electron/copilot-sdk/responses/tool/web-search.ts` - Web Search 工具定义