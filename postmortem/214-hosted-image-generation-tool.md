# Postmortem: 原生生图工具（hosted tool）报错且图片不展示

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-214 |
| **严重级别** | P1 - 高（功能完全不可用 + 上下文/存储被超大 base64 污染） |
| **影响范围** | 所有走 OpenAI Responses API 的 provider（`copilot` 走仓库内 vendored SDK；`openai` / `aihubmix` / `azure` / `custom + openai-responses` 走官方 `@ai-sdk/openai`）在上游侧执行的原生工具：`image_generation`、`web_search`、`code_interpreter`、`file_search`、`local_shell` |
| **用户症状** | 请求生图时聊天里只显示约 3 MB 的 "Large output"，同时报错 `AI_NoSuchToolError: Model tried to call unavailable tool 'image_generation'`；三次生图的 PNG 都能解码，状态是 `output-available`，但从未变成可展示的图片 |
| **修复 Commit** | 见本文件所属提交 |

## 事故描述

上游（Responses API）自己执行的工具，适配层会把 `image_generation_call` 拆成一对
`tool-call` + `tool-result` 流式 chunk，工具名为 `image_generation`。Alma 从不在自己的
tool set 里声明这个工具——它是上游服务端启用的——于是 AI SDK 的工具调用校验器
（`doParseToolCall`）找不到该工具，抛出 `NoSuchToolError`，整轮生成被判失败。

而 `tool-result` chunk **不经过** tool set 校验，照样落进消息里。于是同一次调用同时产生了
两个症状：一个报错的工具卡，和一个装着 3 MB base64 PNG 的 `output-available`——UI 只能把它
渲染成 "⚠ Large output"。用户看到的"报错 + 不展示图片"其实是同一个根因的两半。

## 根因分析

1. **适配层漏了 `dynamic` 标记。** AI SDK 为"运行时定义的、由 provider 执行的工具"留了逃生口：
   `parseProviderExecutedDynamicToolCall` —— 一个未声明的工具调用只有在
   `providerExecuted && dynamic` **同时为真**时才能绕过校验。vendored 的
   `openai-responses-language-model.ts` 和官方 `@ai-sdk/openai` 都只设了 `providerExecuted: true`，
   没有 `dynamic: true`，所以校验必挂。这是 provider 无关的，两边行为完全一致。
2. **hosted 工具的图片没有落盘通道。** Alma 自己的生图路径（`handleImageGenerationRequest`）
   会把结果转成 `file` part 并写进 gallery cache；hosted 工具的结果是一坨普通 JSON，
   base64 只存在于 `output.result` 里，没有任何环节把它变成图片附件。
3. **顺带违反 PM-196。** 那 3 MB base64 会原样进 SQLite、FTS 索引和 WebSocket 广播——
   正是 PM-196 明令禁止的"兆字节进存储/广播"。

## 修复

新增 `electron/tools/hostedProviderTools.ts`，作为 `LanguageModelV3Middleware` 挂在
`getAIModel` 末尾（所有 v3 模型的唯一收口，不按 provider 逐个打补丁）：

1. **未声明的 provider-executed `tool-call` → 补 `dynamic: true`**，走 SDK 自己的逃生口。
   不报错，工具卡按 `dynamic-tool` 正常渲染。注意 `tool-result` chunk 在 provider spec 里
   **根本没有 `providerExecuted` 字段**（SDK 事后硬编码），所以结果侧的判据只能是"工具名未声明"。
2. **图片结果的 base64 写进 gallery cache，换成 URL**：`{ result: <base64> }` →
   `{ image_url, mime_type, bytes }`。格式靠 base64 magic 嗅探（而不是信工具名），
   512 字符长度下限，避免把某个碰巧叫 `data` 的短字段当图片。
3. 渲染端 `extractToolImagePayload` / `ToolResultImage` 学会 URL 形态的图片，
   复用 81b2e2e2 已有的"工具卡下常驻图片 + lightbox"机制。
4. 顺手对齐 vendored SDK 与官方实现：`partial_image` 的 `tool-result` 补上
   `preliminary: true`，否则 SDK 会把渐进预览当成最终结果，最后一帧预览会永久留在消息里。

## 经验教训

- **不声明的工具 ≠ 不会被调用。** 上游服务端启用的 hosted 工具会凭空出现在流里；任何
  "工具必须在我们的 tool set 里"的假设都要给 provider-executed 留口子。
- **报错和"结果没展示"可能是同一个根因的两半**，不要当成两个 bug 分头查。
- **收口比打补丁强。** 同样的缺陷在 vendored SDK 和官方包里各有一份；改在 `getAIModel`
  的 middleware 里，一处覆盖所有 provider，也不会在下次升级 `@ai-sdk/openai` 时回归。
- **任何新的"结果里可能带二进制"的通路，都要先过 PM-196 那一关**：兆字节不进 SQLite、
  不进 FTS、不进广播。

## 相关

- PM-196（渲染进程 OOM：广播拷贝必须与 DB 等值）
- `electron/tools/hostedProviderTools.test.ts`（用 `MockLanguageModelV3` 复现原 bug 并锁住修复）
