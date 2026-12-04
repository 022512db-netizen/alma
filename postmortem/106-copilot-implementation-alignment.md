# Postmortem: Copilot 实现对齐与兼容性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-106 |
| **严重级别** | P1 - 高优先级（核心能力异常，影响 Copilot 模型可用性与稳定性） |
| **影响范围** | 所有通过 Copilot Provider 使用 GPT-5 / GPT-5.x / Claude 等模型的用户；影响流式输出解析、模型参数兼容性、请求头兼容性以及 SDK 加载回退路径 |
| **发生时间** | 2026-04-10 16:21 ~ 2026-04-10 16:35 |
| **持续时间** | 约 14 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故源于我们对 Copilot Provider 的实现与上游参考实现（opencode）之间存在一系列细微但关键的不一致。最初系统基于 `@ai-sdk/openai` 适配 Copilot，但 Copilot 实际并不完全遵循标准 OpenAI Responses API 语义：其流式事件结构、输出项生命周期、推理内容字段、部分模型的接口路由以及特定请求头要求，都与标准实现存在偏差。结果导致系统需要依赖一组脆弱的流修补逻辑来“猜测性兼容”，而这些兼容在 GPT-5、GPT-5.x、Claude 等模型下并不稳定。

对用户而言，问题表现为以下几类：
1. **Copilot GPT-5 系列模型请求不稳定或失败**：Responses API 路由与参数传递不完全正确，导致部分模型生成异常、推理内容缺失或行为不符合预期。
2. **Claude via Copilot 兼容性不足**：缺少 `anthropic-beta` 请求头，导致某些 Claude 能力无法正常启用或流式行为异常。
3. **认证头冲突**：请求包装器保留了 `x-api-key`，同时又注入 `Authorization: Bearer ...`，在 Copilot 环境下可能引发认证歧义或请求被错误处理。
4. **参数不兼容**：对于 Copilot GPT 模型错误传递 `maxOutputTokens`，与上游兼容策略不一致，增加了请求失败或模型行为异常的概率。
5. **SDK 能力探测不足**：当 `chat()` 或 `responses()` 方法不存在时，缺少 `languageModel()` 风格的回退路径，导致某些运行环境下模型初始化失败。

从本质上看，这不是单点 bug，而是一个**适配层设计偏差问题**：我们将 Copilot 视为“近似 OpenAI”的 Provider 来接入，而不是将其作为一个具有独立协议特征、需要专门 SDK 和专用参数映射的 Provider 处理。事故虽未造成数据安全问题，但直接影响了 Copilot 相关模型的核心可用性，因此定级为 **P1**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-10 16:21 | 以自定义 Copilot SDK 替换 `@ai-sdk/openai`，移除对流修补逻辑的依赖 | `cbefe83d` |
| 2026-04-10 16:29 | 对齐 providerOptions 与认证头处理，补充 GPT-5 / GPT-5.x 参数 | `52206a54` |
| 2026-04-10 16:35 | 关闭剩余兼容性缺口：移除 Copilot GPT 的 `maxOutputTokens`、为 Claude 添加 `anthropic-beta`、补充模型加载回退 | `9ac56e69` |

## 根因分析

### 核心问题：将 Copilot 误当作“标准 OpenAI Provider”接入

Copilot 在接口表面上兼容 OpenAI 风格，但在以下关键点上存在差异：

- **Responses API 事件流格式不标准**
- **推理内容字段与生命周期不一致**
- **不同模型族（GPT-5、GPT-5.x、Claude）所需请求参数不同**
- **请求头要求与标准 OpenAI 不同**
- **SDK 能力暴露形式可能不一致，需要回退策略**

这导致原有实现不断通过补丁修正行为，但补丁方式无法从根本上解决协议差异问题。最终需要引入专用 Copilot SDK，并继续补齐与 opencode 参考实现之间的参数和头部差异。

---

### 问题 1: 使用 `@ai-sdk/openai` 处理 Copilot 非标准流协议，导致解析脆弱

**文件**: `electron/copilot-sdk/chat/openai-compatible-chat-language-model.ts`  
**文件**: `electron/copilot-sdk/responses/openai-responses-language-model.ts`  
**文件**: `electron/copilot-sdk/responses/openai-error.ts`

**问题**：  
在此事故之前，Copilot 通过 `@ai-sdk/openai` 进行接入，并在外围依赖 `createOpenAIStreamFixTransform` 之类的修补逻辑处理流事件异常。提交说明明确指出，Copilot 的 Responses API 在多个方面偏离标准 OpenAI 行为，例如：

- 缺失 `output_index`
- 使用逐 token 输出项
- 事件生命周期不完整或畸形

这意味着标准 OpenAI SDK 的假设不成立，任何“流修补”都是脆弱且易回归的。该问题的根因是**协议适配层选型错误**：采用通用 SDK 处理非标准 Provider。

由于 diff 中该提交主要体现为新增 Copilot SDK 文件和替换实现，而非完整删除旧逻辑，以下代码片段体现的是**修复后的专用实现接入痕迹**。

```typescript
// 修复代码
/* eslint-disable @typescript-eslint/no-explicit-any, @typescript-eslint/ban-types, @typescript-eslint/no-this-alias */
import {
    APICallError,
    InvalidResponseDataError,
```

```typescript
// 修复代码
/* eslint-disable @typescript-eslint/no-explicit-any, @typescript-eslint/ban-types, @typescript-eslint/no-this-alias */
import {
    APICallError,
    type JSONValue,
```

**修复**：  
通过 `cbefe83d`，系统引入 `electron/copilot-sdk/` 下的专用 SDK 以原生处理 Copilot 的 Chat Completions 与 Responses API 差异，不再依赖对标准 OpenAI stream 的后处理修补。这一修复的核心价值不在于单个代码片段，而在于**架构切换**：

- 用专用 Copilot SDK 替代 `@ai-sdk/openai`
- GPT-5+ 模型优先走 Responses API
- 非 GPT-5+ 继续走 Chat Completions
- 使用 `networkFetch` 直连，绕过此前为 OpenAI 流修补而设计的中间层
- 移除 Copilot 特有的 stream patch 逻辑，避免后续叠加更多兼容分支

这属于一次**根因级修复**，不是局部补丁。

---

### 问题 2: GPT-5 / GPT-5.x 的 providerOptions 未与参考实现对齐

**文件**: `electron/server.ts`

**问题**：  
原实现仅将“GPT-5+ 且非 `gpt-5-mini`”识别为需要 Responses API 特殊参数的模型，且对 GPT-5.x 的文本输出控制没有补充 `textVerbosity: "low"`。这会造成以下问题：

- 某些 GPT-5 模型未携带推理相关参数
- GPT-5.x 模型行为与 opencode 参考实现不一致
- 模型可能返回不完整的 reasoning 数据，或产生非预期输出格式/冗余内容

```typescript
// 问题代码
// GPT-5+ models (except gpt-5-mini) use Responses API and need reasoning options
const isCopilotResponsesModel = (() => {
    const match = /^gpt-(\d+)/.exec(modelId);
    if (!match) return false;
    return Number(match[1]) >= 5 && !modelId.startsWith('gpt-5-mini');
})();
if (isCopilotResponsesModel) {
    providerOptions.copilot = {
        ...providerOptions.copilot,
        include: ['reasoning.encrypted_content'],
        reasoningSummary: 'auto',
    };
}
console.log(`[ProviderOptions] Set Copilot SDK options for model: ${modelId}, responses: ${isCopilotResponsesModel}`);
```

**修复**：  
修复后不再依赖过于宽泛且易偏差的“数字版本判断 + 特例排除”逻辑，而是直接按 `gpt-5` 前缀处理 GPT-5 系列模型，并针对 `gpt-5.x` 补充 `textVerbosity: 'low'`，与 opencode 实现对齐。

```typescript
// 修复代码
// GPT-5+ models use Responses API and need reasoning options
// Reference: opencode transform.ts lines 478-487
const isGpt5Model = modelId.startsWith('gpt-5');
if (isGpt5Model) {
    providerOptions.copilot = {
        ...providerOptions.copilot,
        include: ['reasoning.encrypted_content'],
        reasoningSummary: 'auto',
    };
    // GPT-5.x models get textVerbosity: "low"
    // Reference: opencode transform.ts (implied by codex/5.2/5.3 handling)
    if (/^gpt-5\.\d/.test(modelId)) {
        providerOptions.copilot.textVerbosity = 'low';
    }
}
console.log(`[ProviderOptions] Set Copilot SDK options for model: ${modelId}`);
```

修复本质上解决了**模型族识别策略与 Provider 参数映射不一致**的问题。

---

### 问题 3: 认证头存在冲突，`x-api-key` 与 Bearer Token 并存

**文件**: `electron/copilot-service.ts`

**问题**：  
Copilot 请求包装器会为每次请求动态注入最新 Copilot Token，但此前未显式移除已有的 `x-api-key`。如果 SDK 或上层调用方预置了占位 `apiKey`，最终请求会同时带有：

- `Authorization: Bearer <copilotToken>`
- `x-api-key: <placeholder or other key>`

在某些代理、网关或 Provider 兼容层中，这会造成认证优先级冲突、请求被错误识别，甚至直接失败。

```typescript
// 问题代码
const headers = new Headers(init?.headers as HeadersInit);
// Override auth with fresh token (replaces SDK's placeholder apiKey)
headers.set('Authorization', `Bearer ${copilotToken.token}`);
headers.set('x-initiator', isAgent ? 'agent' : 'user');
```

**修复**：  
修复后在设置 Bearer Token 前，先删除冲突的 `x-api-key`，确保认证语义唯一。

```typescript
// 修复代码
const headers = new Headers(init?.headers as HeadersInit);
// Remove conflicting auth headers (matching opencode's pattern)
headers.delete('x-api-key');
// Override auth with fresh token (replaces SDK's placeholder apiKey)
headers.set('Authorization', `Bearer ${copilotToken.token}`);
headers.set('x-initiator', isAgent ? 'agent' : 'user');
```

这是一个典型的**兼容包装器没有完全接管认证链路**的问题。修复后，认证头来源统一，避免了隐藏的二义性。

---

### 问题 4: Claude via Copilot 缺少 `anthropic-beta` 头，能力协商不完整

**文件**: `electron/copilot-service.ts`

**问题**：  
Claude 模型通过 Copilot 调用时，与 GPT 模型不同，存在额外的头部协商需求。此前请求包装器虽然识别了视觉请求与发起者类型，但没有针对 Claude 模型增加 `anthropic-beta` 请求头，导致与上游实现存在差距。

```typescript
// 问题代码
if (isVision) {
    headers.set('Copilot-Vision-Request', 'true');
}

return baseFetch(input, { ...init, headers });
```

**修复**：  
通过在解析请求体时识别 `modelName`，若模型名包含 `claude`，则自动补充兼容所需的 beta 头。

```typescript
// 修复代码
let modelName = '';

if (init?.body) {
    try {
        const bodyStr = typeof init.body === 'string' ? init.body : String(init.body);
        const body = JSON.parse(bodyStr);
        modelName = body.model || '';
```

```typescript
// 修复代码
if (isVision) {
    headers.set('Copilot-Vision-Request', 'true');
}
// Add anthropic-beta header for Claude models on Copilot
// Reference: opencode copilot.ts chat.headers hook (line 323-325)
if (modelName.includes('claude')) {
    headers.set('anthropic-beta', 'interleaved-thinking-2025-05-14');
}

return baseFetch(input, { ...init, headers });
```

根因在于**不同模型供应商的附加协商参数未被抽象为 Provider 特定规则**，而是默认沿用了统一头部模板。

---

### 问题 5: Copilot GPT 模型错误传递 `maxOutputTokens`

**文件**: `electron/server.ts`

**问题**：  
原逻辑会根据 Provider 类型和能力覆盖，统一为模型显式设置 `maxOutputTokens`。这对很多 Provider 是必要的，但对 Copilot 下的 GPT 模型，与参考实现不一致。显式传递该参数会增加兼容风险，可能导致请求被拒绝、行为偏差或模型响应异常。

```typescript
// 问题代码
const shouldSetMaxOutputTokens =
    (provider && PROVIDERS_NEEDING_EXPLICIT_MAX_TOKENS.includes(provider.type)) ||
    enabledModel?.capabilityOverrides?.maxOutputTokens !== undefined;
const maxOutputTokens = shouldSetMaxOutputTokens ? mergedModelCapabilities?.maxOutputTokens : undefined;
```

**修复**：  
修复后改为先按原逻辑计算，再对 `provider.type === 'copilot' && modelId.includes('gpt')` 的场景强制移除该参数，保持与 opencode 的 chat.params hook 一致。

```typescript
// 修复代码
const shouldSetMaxOutputTokens =
    (provider && PROVIDERS_NEEDING_EXPLICIT_MAX_TOKENS.includes(provider.type)) ||
    enabledModel?.capabilityOverrides?.maxOutputTokens !== undefined;
let maxOutputTokens = shouldSetMaxOutputTokens ? mergedModelCapabilities?.maxOutputTokens : undefined;

// Match opencode copilot.ts chat.params hook: omit maxOutputTokens for Copilot GPT models
if (provider?.type === 'copilot' && modelId.includes('gpt')) {
    maxOutputTokens = undefined;
}
```

该问题本质是**通用参数策略错误地下放到了需要特殊兼容规则的 Provider**。

---

### 问题 6: Copilot SDK 方法能力探测不完整，缺少回退路径

**文件**: `electron/server.ts`

**问题**：  
原逻辑在模型创建时默认认为 Copilot SDK 一定具备 `responses()` 与 `chat()` 两种方法，然后根据模型是否应走 Responses API 进行分派：

```typescript
// 问题代码
// Use Responses API for GPT-5+ (except gpt-5-mini), matching opencode's logic
const shouldUseResponses = (() => {
    const match = /^gpt-(\d+)/.exec(modelId);
    if (!match) return false;
    return Number(match[1]) >= 5 && !modelId.startsWith('gpt-5-mini');
})();
model = shouldUseResponses ? copilot.responses(modelId) : copilot.chat(modelId);
```

这一假设在不同构建产物、SDK 版本或运行时能力差异下并不稳健。如果某些环境没有暴露 `responses` 或 `chat`，会直接导致模型初始化失败。

**修复**：  
修复后在分派前先检查方法是否存在，若不存在则回退到通用调用入口 `copilot(modelId)`。

```typescript
// 修复代码
// Use Responses API for GPT-5+ (except gpt-5-mini), matching opencode's logic
// Reference: opencode provider.ts shouldUseCopilotResponsesApi + loader
const shouldUseResponses = (() => {
    const match = /^gpt-(\d+)/.exec(modelId);
    if (!match) return false;
    return Number(match[1]) >= 5 && !modelId.startsWith('gpt-5-mini');
})();
// Fallback to languageModel() if chat/responses not available (opencode pattern)
if (!copilot.responses || !copilot.chat) {
    model = copilot(modelId);
} else {
    model = shouldUseResponses ? copilot.responses(modelId) : copilot.chat(modelId);
}
```

该问题属于**SDK 能力检测缺失**，根因是对第三方/自定义 SDK 暴露面的假设过强。

---

### 问题 7: 模型路由、推理参数、头部逻辑分散，导致对齐成本高且易遗漏

**文件**: `electron/copilot-service.ts`  
**文件**: `electron/server.ts`

**问题**：  
从三个提交可以看出，Copilot 的兼容逻辑分散在两个层面：

1. **请求层**：`createCopilotFetch()` 负责 token、header、vision、agent 判定
2. **模型装载/参数层**：`server.ts` 负责路由 Responses/Chat、设置 providerOptions、裁剪参数

这种分层本身合理，但在缺少统一“Copilot 兼容规范”的情况下，很容易发生以下情况：

- 一处对齐了 GPT-5 规则，另一处漏了 Claude 规则
- 一处改了模型路由，另一处仍保留旧参数策略
- 实现靠 commit 逐步“补洞”，而不是一次性由规范驱动生成

**修复**：  
三次提交联合完成了以下收敛：

- 使用专用 Copilot SDK 处理协议差异
- 在请求层统一处理认证头、Claude beta 头、vision/agent 头
- 在参数层统一处理 GPT-5 推理参数、GPT-5.x `textVerbosity`
- 在模型装载层统一处理 Responses API 路由与回退

这说明事故的根因不只是代码 bug，更是**Provider 适配规则没有形成单一真相源（Single Source of Truth）**。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `52206a54` | fix(copilot): align provider options with opencode's implementation |
| `9ac56e69` | fix(copilot): close remaining gaps with opencode's implementation |
| `cbefe83d` | refactor: replace @ai-sdk/openai with custom Copilot SDK ported from opencode |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **模型请求失败** | 高 | Copilot GPT-5 / GPT-5.x 在错误路由或参数不兼容时，可能直接请求失败或返回异常 |
| **推理内容缺失/异常** | 高 | 未正确设置 `include`、`reasoningSummary` 等参数时，reasoning 数据可能缺失或格式异常 |
| **Claude 兼容性下降** | 中 | 缺少 `anthropic-beta` 头时，Claude via Copilot 的能力协商不完整，影响特定推理/流式特性 |
| **认证异常** | 中 | `x-api-key` 与 `Authorization` 并存可能造成认证冲突或请求被错误处理 |
| **输出控制不一致** | 中 | GPT-5.x 未设置 `textVerbosity: "low"`，输出长度/风格可能与预期不一致 |
| **运行时初始化失败** | 中 | 当 SDK 未暴露 `chat()`/`responses()` 时，缺少回退会导致模型实例创建失败 |

## 经验教训

### 1. 非标准兼容 Provider 不能依赖“通用 SDK + 补丁”长期运行

Copilot 虽然在接口风格上接近 OpenAI，但其实际协议、事件流和模型兼容参数并不等同于标准 OpenAI。使用通用 SDK 强行适配，在早期可能能跑通主路径，但随着模型族扩展（GPT-5、Claude、vision、reasoning），补丁会越来越脆弱，最终形成高维护成本和高回归风险。

**行动项**: 对所有“表面兼容 OpenAI”的 Provider 建立分级标准：凡存在流协议差异、头部协商差异、模型参数差异的，必须优先使用专用适配层或专用 SDK。

### 2. Provider 兼容规则必须有单一真相源

本次修复横跨 `server.ts` 与 `copilot-service.ts`，分别处理路由、providerOptions、请求头和参数裁剪。如果没有统一规范，团队只能通过“发现一个问题补一个问题”的方式逐步靠近正确行为，这极易遗漏边界条件。

**行动项**: 建立 `copilot compatibility matrix`，集中定义每个模型族的：
- 接口路由（chat / responses）
- 必需请求头
- 必需 providerOptions
- 禁止传递的参数
- 回退策略

### 3. 对照上游参考实现时，应从行为测试而非代码片段复制出发

本次多个修复都标注“matching opencode”或“Reference: opencode ...”。这说明我们已有正确参考实现，但缺少自动化机制来验证“是否真的对齐”。如果只有人工 diff，而没有契约测试，最终仍会出现参数漏配、header 漏配、回退逻辑遗漏等问题。

**行动项**: 建立基于参考实现的行为级回归测试，验证同一模型、同一输入下生成的请求结构与关键头部是否一致。

## 预防措施

### 短期
- [ ] 为 Copilot GPT-5、GPT-5.x、gpt-5-mini、Claude 分别增加集成测试，覆盖请求头、providerOptions、参数裁剪与接口路由
- [ ] 为 `createCopilotFetch()` 增加请求快照日志（脱敏），验证 `Authorization`、`x-api-key`、`anthropic-beta`、`Copilot-Vision-Request` 的最终组合
- [ ] 为模型装载逻辑增加运行时断言和告警，当 `chat()` / `responses()` 缺失时记录 fallback 命中率
- [ ] 补充针对 Responses API 流事件的契约测试，覆盖 reasoning、output item 生命周期和异常事件顺序

### 长期
- [ ] 将 Copilot 的模型路由、参数规则、请求头策略抽象为统一配置层，避免散落在多个文件中手写判断
- [ ] 建立 Provider 兼容性测试基线，对照 opencode 或其他参考实现进行自动 diff
- [ ] 为所有第三方 Provider 设计“协议适配成熟度评估”，禁止在核心路径长期依赖临时 stream fix transform
- [ ] 建立模型族级别的发布前检查清单，新增/变更模型时必须验证 chat / responses 路由、头部、参数与回退策略

## 相关文档

- `electron/copilot-service.ts` - Copilot 请求包装器；负责 token 注入、认证头清理、vision/agent/Claude 头处理
- `electron/server.ts` - Copilot 模型装载、Responses/Chat 路由、providerOptions 注入、参数裁剪与 fallback 逻辑
- `electron/copilot-sdk/chat/openai-compatible-chat-language-model.ts` - Copilot Chat Completions 专用语言模型实现
- `electron/copilot-sdk/responses/openai-error.ts` - Copilot Responses API 错误处理实现
- `electron/copilot-sdk/responses/openai-responses-language-model.ts` - Copilot Responses API 专用语言模型实现
- `electron/copilot-sdk/responses/tool/file-search.ts` - Copilot Responses API 文件搜索工具定义
- `electron/copilot-sdk/responses/tool/image-generation.ts` - Copilot Responses API 图片生成工具定义
- `electron/copilot-sdk/responses/tool/local-shell.ts` - Copilot Responses API 本地 shell 工具定义