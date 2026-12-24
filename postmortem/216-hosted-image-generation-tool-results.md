# Postmortem: 托管图片生成工具结果处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-216 |
| **严重级别** | P1 - 高（核心对话流程中断 / 线程不可恢复） |
| **影响范围** | 使用 OpenAI Responses API 托管 `image_generation` 能力的线程；所有历史消息中存在损坏图片 base64 的线程 |
| **发生时间** | 2026-09-09 ~ 2026-09-10 |
| **持续时间** | 约 7.8 小时（从首个修复到第二个修复） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故实际由两个相邻缺陷叠加形成，均围绕“托管图片生成工具结果”的处理链路：

1. **托管图片生成工具结果无法渲染，并导致本轮生成失败。**

   当用户通过 OpenAI Responses API 兼容后端生成图片时，上游会在服务端执行 `image_generation_call`。适配器将其转换为 AI SDK 的 `tool-call` + `tool-result` 对，工具名统一为 `image_generation`。但 Alma 从未在本地声明 `image_generation`，因为该工具由上游服务端启用，不在客户端工具集里。

   AI SDK 会对 `tool-call` 做工具可用性校验，于是本轮直接失败：

   ```text
   AI_NoSuchToolError: Model tried to call unavailable tool 'image_generation'
   ```

   同时，`tool-result` 分片没有经过同一套工具集校验，3 MB 的 base64 PNG 结果仍然落入消息中。UI 既无法展示图片，又只能将这部分输出显示为 “Large output”。用户看到的最终现象是“报错 + 图片不展示”。

2. **损坏的图片 base64 结果会在后续每一轮重放，导致线程永久卡死。**

   工具结果并不会只存在于当前轮次，而是会在之后每一轮对话中重放给模型。一旦历史消息中某个图片 `tool-result` 的 base64 被污染（例如脱敏处理重写了中间部分、截断破坏编码、或工具返回了原始字节），provider 会拒绝后续所有请求：

   ```text
   messages.208.content.0.tool_result.content.1.image.source.base64:
   string argument should contain only ASCII characters
   ```

   这意味着该线程从出现损坏结果开始即进入不可恢复状态。后台自动恢复、cron 等自动化轮次只会留下难以定位的一行 “Generation failed”，而网关又会把 provider 错误折叠为 “Invalid Anthropic Messages API request”，进一步丢失错误坐标，最终报告几乎无法诊断。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-09 16:30 | 修复托管 `image_generation` 结果渲染问题，避免本轮因 `NoSuchToolError` 失败 | `3683ca0f` |
| 2026-09-10 00:18 | 增加模型消息统一清理，避免损坏的 base64 图片结果使线程永久卡死 | `4b31d8ce` |

## 根因分析

### 问题 1: 托管工具 `image_generation` 未被本地声明，SDK 校验拒绝调用

**文件**: `electron/server.ts`, `electron/tools/hostedProviderTools.ts`

**问题**：

OpenAI Responses API 后端会在服务端自行执行部分工具。适配器将 `image_generation_call` 转成 AI SDK 的 `tool-call` 与 `tool-result` 对，工具名是 `image_generation`。但该工具从不包含在 Alma 的本地工具声明中，因为它是上游服务端启用的能力。

AI SDK 将 `tool-call` 校验为“模型试图调用未声明的工具”，因此直接抛出 `NoSuchToolError`。这个错误最终被 UI 掩盖为普通错误提示。同时，`tool-result` 分片没有经过相同的工具集校验，因此 3 MB base64 PNG 继续进入消息，UI 只能以 “Large output” 形式显示。

**修复前**，`getAIModel` 在返回模型前没有对托管工具做任何归一化：

```typescript
// 修复前：getAIModel 直接返回模型，托管工具调用未被处理
return model;
```

**修复**：

在所有 provider 模型流经的唯一汇聚点 `getAIModel` 中挂载 `LanguageModelV3Middleware`：

```typescript
// 修复代码
if ((model as { specificationVersion?: string })?.specificationVersion === 'v3') {
    model = wrapLanguageModel({
        model,
        middleware: this.getHostedProviderToolMiddleware() as any,
    });
}

return model;
```

该中间件的策略是：

- 对未声明的 provider-executed 工具调用设置 `dynamic: true`，这是 AI SDK 为运行时定义的托管工具提供的机制，避免 `NoSuchToolError`。
- 对托管图片结果进行 base64 格式嗅探，将图片 base64 写入 gallery cache，并将消息中的 payload 替换为 URL，避免 3 MB base64 进入 SQLite 和 WebSocket 广播。

### 问题 2: `partial_image` 预览帧缺少 `preliminary` 标记

**文件**: `electron/copilot-sdk/responses/openai-responses-language-model.ts`

**问题**：

流式图片生成过程中会先输出渐进式预览帧。当前已 vendored 的 Responses 适配器在生成 `partial_image` 工具结果时没有设置 `preliminary: true`，导致 AI SDK 将预览帧误认为最终输出。结果是最后一个预览帧会错误地粘在最终消息中。

**问题代码**：

```typescript
result: {
    result: value.partial_image_b64,
} satisfies z.infer<typeof imageGenerationOutputSchema>,
```

**修复代码**：

```typescript
result: {
    result: value.partial_image_b64,
} satisfies z.infer<typeof imageGenerationOutputSchema>,
// Progressive preview, not the finished image: without
// this flag the SDK treats the partial as the final
// output and the last preview sticks in the message.
preliminary: true,
```

### 问题 3: 损坏的 base64 图片结果在每轮重放，导致线程永久卡死

**文件**: `electron/modelMessageSanitizer.ts`, `electron/server.ts`

**问题**：

工具结果是可重放数据：线程中任意一轮产生图片结果后，它都会在后续每一轮被重新发送给 provider。如果某个 base64 payload 被破坏——例如脱敏重写、截断或工具返回原始字节——provider 会拒绝该请求，且该错误会持续发生在该线程的所有后续请求中。

仅靠每个工具生产者自己校验是不安全的：`Read` 会校验 payload，但 `Screenshot` / MCP / browser 工具不会，未来新增工具也无法保证。因此必须在转换后的模型消息上做一次集中式清理。

修复前，转换后的工具消息直接发送给 provider：

```typescript
let convertedMessages = await convertToModelMessages(
    normalizedMessages,
    selectedTools ? { tools: selectedTools } : undefined
);
```

修复后，在转换后、上行前统一调用清理器：

```typescript
let convertedMessages = withSanitizedModelMessages(
    await convertToModelMessages(
        normalizedMessages,
        selectedTools ? { tools: selectedTools } : undefined
    )
);
```

新增的 `modelMessageSanitizer.ts` 会扫描所有工具结果中的图片/文件 payload，并根据 provider 的实际限制进行 base64 合法性检查：

```typescript
const INVALID_BASE64_CHAR = /[^A-Za-z0-9+/=\s]/;

// ...

if (base64 === undefined || !INVALID_BASE64_CHAR.test(base64)) return block;

const kind = String(block.mediaType ?? '').startsWith('image/') ? 'image' : 'file';
dropped.push(
    `messages.${messageIndex}.content.${partIndex}.tool_result.content.${blockIndex}.${kind}.source.base64`
);

return {
    type: 'text' as const,
    text: '[attachment unavailable: the stored payload is not valid base64 and was dropped so the request could be sent; re-run the tool to view it]',
};
```

这带来三个效果：

- 无效 payload 被降级为文本说明，当前轮次可以正常发出，线程不再永久卡死。
- 丢弃动作使用 provider 自己的错误坐标格式记录日志，下一次出现时本地日志即可定位。
- 正常 base64 不会被修改，白名单字符与 provider 实际拒绝的字符完全一致。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3683ca0f` | `fix(tools): render hosted image_generation results instead of failing the turn` |
| `4b31d8ce` | `fix(chat): a corrupted tool-result image must not wedge the thread forever` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **核心对话失败** | 高 | 使用托管 `image_generation` 的轮次被 SDK 拒绝，用户看到普通错误提示，无法生成图片 |
| **图片无法展示** | 高 | 3 MB base64 PNG 未渲染为图片，仅显示 “Large output” |
| **线程永久卡死** | 严重 | 损坏的 base64 工具结果在每轮重放，用户无法继续该线程，只能放弃或新建线程 |
| **存储与网络压力** | 中 | 大体积 base64 原样进入消息、SQLite 与 WebSocket 广播，造成不必要负担 |
| **预览帧覆盖最终结果** | 中 | `partial_image` 缺少 `preliminary`，导致最后一个渐进式预览帧粘在消息中 |
| **诊断困难** | 中 | 自动化轮次只显示一行 “Generation failed”，网关折叠错误信息，丢失可定位坐标 |

## 经验教训

### 1. 托管工具调用必须显式归一化，不能依赖本地声明

OpenAI Responses API 兼容后端会在服务端执行工具，这些工具不会出现在本地工具列表中。AI SDK 对 `tool-call` 与 `tool-result` 的校验并不对称，导致“调用失败但结果仍进入消息”的撕裂状态。

应在所有 provider 汇聚点对托管工具调用统一标注 `dynamic: true`，并在同一层对结果进行业务归一化。

**行动项**: 审查所有 Responses API 托管工具（`image_generation`、`web_search`、`code_interpreter` 等）的适配逻辑，确保它们都不会因未声明而触发 `NoSuchToolError`。

### 2. 对可重放数据必须做集中式最后一道清理

工具结果会被后续每一轮重放，因此单个损坏 payload 就能使线程永久失败。每个工具各自校验无法覆盖所有来源，必须在一个所有上行流量必经的边界做集中清理。

**行动项**: 在消息转换完成、发送 provider 之前建立统一的 `sanitizeModelMessages` 清理层，并保证日志使用 provider 同等坐标。

### 3. 二进制输出应在进入消息存储与广播前转为引用

大体积 base64 不应进入 SQLite 或 WebSocket 广播。应尽早将图片等二进制数据持久化到缓存，并在消息中只保留 URL 或其他轻量引用。

**行动项**: 扩展该模式到所有托管图片结果，并建立“二进制数据必须先持久化、后进入消息”的前端/后端约定。

## 预防措施

### 短期

- [ ] 添加针对托管 `image_generation` 调用序列的回归测试，覆盖 `NoSuchToolError` 与 base64 清理路径。
- [ ] 审查其他 Responses API 托管工具是否存在同类未声明工具调用问题。
- [ ] 对 `modelMessageSanitizer` 丢弃事件增加日志与可观测性，确保能通过本地日志定位 provider 坐标。
- [ ] 检查现有线程中是否已有被污染 base64 结果，并在加载历史消息时执行只读校验。

### 长期

- [ ] 建立统一的消息出站清理管道，所有 provider 上行消息必须经过 base64、引用完整性与工具声明校验。
- [ ] 将 vendored Responses 适配器与官方 SDK 对齐，并补充 `preliminary` 等流式语义字段的兼容性测试。
- [ ] 建立二进制附件持久化策略，消息存储与 WebSocket 广播中禁止携带大体积 base64。
- [ ] 为自动化轮次增加更详细的 provider 错误采集，避免网关折叠原始错误信息。

## 相关文档

- `electron/tools/hostedProviderTools.ts` - 托管工具中间件：动态工具标注、base64 图片持久化与 URL 重写
- `electron/tools/hostedProviderTools.test.ts` - 使用 `MockLanguageModelV3` 复现并验证托管工具问题
- `electron/modelMessageSanitizer.ts` - 上行前模型消息清理器
- `electron/modelMessageSanitizer.test.ts` - 清理器单元测试
- `electron/server.ts` - 在 `getAIModel` 中挂载中间件，并在两个转换出口调用清理器
- `electron/copilot-sdk/responses/openai-responses-language-model.ts` - 对齐 `preliminary: true` 流式语义
- `postmortem/214-hosted-image-generation-tool.md` - 问题相关历史记录