# Postmortem: AI 模型流式响应与代理兼容性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-239 |
| **严重级别** | P1 - 高 (核心功能不可用，无数据安全问题) |
| **影响范围** | 使用 OpenCode Go `muse-spark-*`、`grok-*`、`gpt-*` 模型家族的用户；所有经由会返回 SSE 响应代理执行后台模型任务的用户 |
| **发生时间** | 2026-09-15 |
| **持续时间** | 约 15 分钟（按首次修复到最后一次修复提交计算） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互关联但独立的模型流式响应与代理兼容性问题。

第一个问题是 OpenCode Go 的 `muse-spark-*`、`grok-*`、`gpt-*` 模型家族实际仅通过 OpenAI Responses API（`POST /responses`）提供服务，但 Alma 此前将其路由到了 `/chat/completions`。这导致用户的提问可以正常显示，但 AI 回复永远不会渲染，token 计数始终为 0。由于标题生成等后台任务可能使用不同的工具模型，因此线程标题仍可能生成，进一步掩盖了对话模型不可用的问题。

第二个问题是部分中继代理会忽略 `stream: false`，即使上游渠道处于流式模式，也会对非流式请求返回 `text/event-stream`。所有后台模型任务（工具分析、线程标题、记忆、摘要）都通过 `generateText` 执行，因此 SDK 会尝试将 SSE 响应作为 JSON 解析，抛出 `Invalid JSON response`，后台任务静默失败。工具模型测试错误地显示 "Selected tools: none"，即使用户的代理日志中明明有有效响应。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 18:01 | 修复代理对非流式请求返回 SSE 导致的后台任务失败；补充真实工具模型测试错误上报 | `ca5c3eeb` |
| 2026-09-15 18:15 | 修复 OpenCode Go `muse-spark/grok/gpt` 系列模型路由至 Responses API | `b076b028` |

## 根因分析

### 问题 1: OpenCode Go Responses-only 模型家族被错误路由到 Chat Completions

**文件**: `electron/opencode-go-provider.ts`、`electron/ai-model.ts`、`electron/database-schema.ts`、`electron/api-spec-generator.ts`

**问题**：OpenCode Go 的 `muse-spark-*`、`grok-*`、`gpt-*` 模型家族在 models.dev 中标记为 `provider.npm: "@ai-sdk/openai"`，OpenCode 本身通过 `createOpenAI(...).languageModel(id)` 解析这些模型，并仅通过 `POST /responses` 提供服务。但 Alma 的传输协议解析逻辑只识别 `anthropic` 和 `openai-chat` 两种格式，并且默认兜底为 `openai-chat`。因此这些 Responses-only 家族被错误发送到 `/chat/completions`，服务端返回 `Internal server error`。

```typescript
// 问题代码 — electron/opencode-go-provider.ts
export type OpenCodeGoApiFormat = 'openai-chat' | 'anthropic';

// 只有 anthropic 家族被识别，其他全部兜底为 openai-chat
return ANTHROPIC_MODEL_FAMILIES.some(pattern => pattern.test(modelId)) ? 'anthropic' : 'openai-chat';

// 持久化的旧 openai-chat 猜测被无条件信任，导致错误路由持续存在
const stored = availableModels?.find(model => model.id === modelId)?.apiFormat;
return stored === 'anthropic' || stored === 'openai-chat' ? stored : resolveOpenCodeGoApiFormat(modelId);
```

同时数据库 schema 和 API spec 中的 `apiFormat` 联合类型也没有包含 `openai-responses`：

```typescript
// 问题代码 — electron/database-schema.ts / electron/api-spec-generator.ts
apiFormat?: 'openai-chat' | 'anthropic';
```

**修复**：新增 `openai-responses` 传输格式，并从 catalog hints 与模型家族两个维度识别 Responses-only 模型。对于旧版本持久化的 `openai-chat` 猜测，如果当前启发式判断为 Responses-only 家族，则自动升级，不需要用户重新拉取模型目录。

```typescript
// 修复代码 — electron/opencode-go-provider.ts
export type OpenCodeGoApiFormat = 'openai-chat' | 'openai-responses' | 'anthropic';

/**
 * Families OpenCode Go serves only through the OpenAI Responses API
 * (`POST /responses`). Mirrors models.dev, where these opencode-go entries
 * carry `provider.npm: "@ai-sdk/openai"` and opencode itself resolves them
 * with `createOpenAI(...).languageModel(id)` — Chat Completions answers
 * "Internal server error" for them.
 */
const RESPONSES_MODEL_FAMILIES = [/^muse-spark/i, /^grok-/i, /^gpt-/i];

// 解析时优先识别 @ai-sdk/openai / /responses 作为 Responses API 提示
if (hint.includes('@ai-sdk/openai') || hint.includes('/responses')) return 'openai-responses';

// 家族兜底
if (ANTHROPIC_MODEL_FAMILIES.some(pattern => pattern.test(modelId))) return 'anthropic';
if (RESPONSES_MODEL_FAMILIES.some(pattern => pattern.test(modelId))) return 'openai-responses';
return 'openai-chat';
```

数据库 schema 和 API spec 也同步扩展：

```typescript
// 修复代码 — electron/database-schema.ts / electron/api-spec-generator.ts
apiFormat?: 'openai-chat' | 'openai-responses' | 'anthropic';
```

此外，`getStatelessResponsesProviderOptions` 为 OpenCode Go 的 Responses-only 模型提供了与 opencode 本身一致的无状态策略：

```typescript
// 修复代码 — electron/ai-model.ts
if (provider.type === 'opencode-go' && getOpenCodeGoModelApiFormat(modelId, provider.dbProvider?.availableModels) === 'openai-responses') {
    return {
        openai: {
            store: false,
            include: ['reasoning.encrypted_content'],
            reasoningSummary: 'auto',
        },
    };
}
```

---

### 问题 2: 代理忽略 `stream: false`，非流式请求收到 SSE 响应后静默失败

**文件**: `electron/streaming-fallback.ts`、`electron/ai-model.ts`、`electron/server.ts`、`electron/tool-analysis.ts`

**问题**：所有后台模型任务（工具分析、线程标题、记忆、摘要）都依赖 `generateText`，即非流式请求。但部分中继代理会忽略 `stream: false`，只要上游渠道是流式的，就总是返回 `text/event-stream`。SDK 的非流式 JSON 响应处理器会因此抛出 `Invalid JSON response`，整个任务直接失败。此前没有中间件检测这种错误并重放流式请求，导致工具分析返回 "Analysis failed"，服务端进一步把失败误报为模型能力不足。

```typescript
// 问题代码 — electron/ai-model.ts
export async function getAIModel(provider: Provider, modelId: string, options?: { sessionId?: string }) {
    return withUniversalMultimodalInput(await getRawAIModel(provider, modelId, options));
}

// 插件模型入口同样没有兜底
const model = await getAIModelForPluginProvider(providerId, modelId);
return withUniversalMultimodalInput(model);
```

服务端对工具模型测试的错误处理过于粗糙，丢失真实请求错误：

```typescript
// 问题代码 — electron/server.ts
res.json({
    success: false,
    error: `Model failed to identify "${expectedTool}" tool for test message. Selected tools: ${selectedTools.length > 0 ? selectedTools.join(', ') : 'none'}`,
    selectedTools,
    testMessage,
    expectedTool,
});
```

**修复**：新增模型级中间件 `withStreamingFallback`，同时支持 AI SDK v3 和 v4。当捕获到 `APICallError` 且其响应体或 `content-type` 表明是事件流时，中间件会使用 `doStream` 重放同一次调用，并把流重新折叠为 `generate` 结果。任何其他错误原样重新抛出，保证认证、配额、参数校验等真实失败不会被重复重试或混淆。

```typescript
// 修复代码 — electron/streaming-fallback.ts
/** True when a non-streaming request was answered with an SSE body. */
export function isEventStreamResponseError(error: unknown): boolean {
    if (!APICallError.isInstance(error)) return false;
    const contentType = Object.entries(error.responseHeaders ?? {}).find(([k]) => k.toLowerCase() === 'content-type')?.[1];
    if (typeof contentType === 'string' && contentType.toLowerCase().includes('text/event-stream')) return true;
    const body = typeof error.responseBody === 'string' ? error.responseBody.trimStart() : '';
    return body.startsWith('data:') || body.startsWith('event:') || body.startsWith(': ');
}
```

两个模型获取入口都统一包上该中间件：

```typescript
// 修复代码 — electron/ai-model.ts
return withStreamingFallback(withUniversalMultimodalInput(await getRawAIModel(provider, modelId, options)));

return withStreamingFallback(withUniversalMultimodalInput(model));
```

服务端也改为优先返回真实的请求/解析错误，避免把请求失败误判成模型能力不足：

```typescript
// 修复代码 — electron/server.ts
error:
    analysisResult.error ??
    `Model failed to identify "${expectedTool}" tool for test message. Selected tools: ${selectedTools.length > 0 ? selectedTools.join(', ') : 'none'}`,
```

---

### 问题 3: 工具分析错误信息被吞掉，根因无法暴露

**文件**: `electron/tool-analysis.ts`

**问题**：工具分析失败时只返回笼统的 `Analysis failed`，没有保留真实请求或解析错误。服务端只能根据 `selectedTools` 数量推断是模型能力不足，而实际上可能是代理返回了错误格式、请求超时、鉴权失败等。

**修复**：工具分析返回值新增 `error` 字段，把真实的请求/解析错误返回给调用方。`testToolModel` 接口优先展示该错误，例如 `Tool model request failed: …`，而不是继续报告 "Selected tools: none"。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ca5c3eeb` | fix(ai): survive proxies that answer non-streaming requests with SSE; report the real tool-model test error |
| `b076b028` | fix(opencode-go): route muse-spark/grok/gpt families through the Responses API |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **模型回复缺失** | 高 | OpenCode Go `muse-spark-*`、`grok-*`、`gpt-*` 用户消息可见，但 AI 回复永不渲染，token 计数为 0 |
| **后台任务静默失败** | 高 | 工具分析、线程标题、记忆、摘要等后台任务因 SSE 响应解析失败而停止 |
| **诊断信息误导** | 中 | 工具模型测试错误显示 "Selected tools: none"，掩盖真实请求失败 |
| **持久化状态污染** | 中 | 旧版本持久化的 `openai-chat` 格式继续影响 Responses-only 模型，需特殊升级逻辑 |
| **开发测试覆盖不足** | 低 | 缺少针对 Responses-only 路由和 SSE 兜底的回归测试 |

## 经验教训

### 1. 传输协议协商不能只依赖默认兜底

当 provider 拥有多协议模型时，不能简单地把未知模型兜底到 `openai-chat`。必须解析 catalog hints（如 `@ai-sdk/openai`、`/responses`），并维护针对特殊模型家族的明确路由表。否则模型目录一旦没有传输提示，所有 Responses-only 模型都会被错误路由。

**行动项**: 为所有混合协议 provider 建立模型家族的协议协商矩阵，并编写单元测试覆盖每个家族。

### 2. 外部代理可能破坏流式请求契约

`stream: false` 不是所有代理都会遵守的硬性保证。系统必须假设中继代理可能返回与请求类型不匹配的响应，并在模型层面实现恢复机制，而不是让 SDK 自然抛出 `Invalid JSON response` 后直接失败。

**行动项**: 将 `withStreamingFallback` 作为所有 `getAIModel` 入口的必备中间件，并覆盖重新重放和非 SSE 错误的回归测试。

### 3. 错误报告应保留根因，不能降级为能力判断

当请求失败时，不应把失败结果转化为 "模型能力不足" 或 "Selected tools: none"。错误响应必须区分 `请求失败`、`解析失败` 与 `模型选择错误`，否则用户会误判模型质量问题，而实际上只是代理或协议错误。

**行动项**: 所有后台模型任务返回结构化错误对象，包含 `error` 字段，并在 UI/API 层优先展示根因。

### 4. 持久化 provider 元数据需要迁移与升级策略

旧版本写入数据库的 `apiFormat: 'openai-chat'` 可能是错误猜测，不能永远信任。因此需要在新版本中识别这些陈旧值并自动升级，避免强制用户重新拉取模型目录。

**行动项**: 为持久化模型元数据引入 schema version 和迁移函数，当启发式结果变化时自动升级旧值。

## 预防措施

### 短期

- [ ] 为 OpenCode Go `muse-spark-*`、`grok-*`、`gpt-*` 增加真实 Responses API round-trip 集成测试
- [ ] 为 `withStreamingFallback` 增加测试：代理忽略 `stream:false`、正常代理不重放、非 SSE 错误原样抛出
- [ ] 审查所有 `generateText` 调用，确认已统一包上 `withStreamingFallback`
- [ ] 上线后观察 OpenCode Go `/responses` 请求占比、工具模型测试错误率以及标题生成成功率

### 长期

- [ ] 建立统一的 provider 协议协商层，集中管理 catalog hint、模型家族与持久化 `apiFormat` 的升级规则
- [ ] 对持久化 `apiFormat` 引入 schema version 和自动迁移机制
- [ ] 为所有后台模型任务建立错误分类体系，区分 API 请求失败、响应解析失败和模型能力不足
- [ ] 添加 E2E 测试覆盖代理返回 SSE 给非流式请求的真实链路场景

## 相关文档

- `electron/opencode-go-provider.ts` - OpenCode Go 传输格式解析与模型创建
- `electron/opencode-go-provider.test.ts` - OpenCode Go 路由、身份头与持久化升级测试
- `electron/ai-model.ts` - 模型获取入口、`withStreamingFallback` 接入、无状态 Responses 选项
- `electron/ai-model.stateless.test.ts` - 无状态 Responses 重放策略测试
- `electron/streaming-fallback.ts` - SSE 响应检测与流折叠中间件
- `electron/streaming-fallback.test.ts` - SSE 兜底行为回归测试
- `electron/tool-analysis.ts` - 工具分析结构化错误返回
- `electron/server.ts` - 工具模型测试 API 错误上报
- `electron/database-schema.ts` - Provider 模型 `apiFormat` schema 扩展
- `electron/api-spec-generator.ts` - API 类型生成器中 `apiFormat` 联合类型扩展
- `src/types/api.ts` - 前端 API 类型同步