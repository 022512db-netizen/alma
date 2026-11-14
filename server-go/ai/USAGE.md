# server-go/ai

A Go port of the subset of the Vercel AI SDK that Alma's Node backend uses.
Stdlib only. Pinned against these TS versions (the goldens are produced by
exactly these, see `testdata/gen/package.json`):

| package | version | Go package |
|---|---|---|
| ai | 7.0.30 | `ai` |
| @ai-sdk/provider | 4.0.3 | `ai/provider` |
| @ai-sdk/provider-utils | 5.0.10 | `ai/providerutils` |
| @ai-sdk/openai | 4.0.15 | `ai/openai` (chat + responses) |
| @ai-sdk/openai-compatible | 3.0.11 | `ai/openaicompat` |
| @ai-sdk/anthropic | 4.0.15 | `ai/anthropic` |
| @ai-sdk/google | 4.0.17 | `ai/google` |
| @ai-sdk/azure | 4.0.16 | `ai/azure` |
| @ai-sdk/deepseek | 3.0.11 | `ai/deepseek` |
| @openrouter/ai-sdk-provider | 3.0.0 | `ai/openrouter` |

`ai/jsjson` holds the JSON value model (ordered objects, JS-style
`JSON.stringify` output) that makes request bodies and stream parts
byte-compatible with TS. `ai/internal/golden` is the test harness.

## Golden tests

`testdata/gen/<pkg>.mjs` runs the real TS SDK against the fake HTTP responses
in `testdata/cases/<pkg>/*.json` and writes `testdata/golden/<pkg>/*.json`
(request URL/headers/body, every stream part, results, errors). The Go tests
replay the same responses through `httptest` and compare semantically
(request bodies byte for byte).

Regenerate on mac1, then sync back (never edit a golden by hand):

```sh
mac-run -C <worktree> sh -c 'cd server-go/ai/testdata/gen && GOLDEN_OUT=$HOME/ai-golden-out sh run.sh core.mjs'
rsync -a mac1:ai-golden-out/core/ server-go/ai/testdata/golden/core/
```

Cases: core 18, ui 33, openai-chat 17, openai-responses 24, azure 9,
anthropic 20, google 16, openaicompat 10, deepseek 4, openrouter 6 (157).

Run: `mac-run -C <worktree> sh -c 'cd server-go && go test ./ai/...'`.

## Alma import inventory (electron/, non-test)

123 files import `ai`, `@ai-sdk/*` or `@openrouter/ai-sdk-provider`.

### Providers

| import | sites | Go |
|---|---|---|
| `createOpenAI` (`@ai-sdk/openai`, 9 files) | ai-model.ts, server.ts, thinkingBinding.ts, reasoning-provider-options.ts | `openai.New` (`.Chat`, `.Responses`, `.LanguageModel`) |
| `createAzure` (3) | ai-model.ts, server.ts | `azure.New` |
| `createAnthropic` (6) | ai-model.ts (anthropic, kimi, claude-subscription), server.ts | `anthropic.New` |
| `createGoogleGenerativeAI` (4) | ai-model.ts, server.ts | `google.New` |
| `createDeepSeek` (2) | ai-model.ts, deepseek-language-model.ts | `deepseek.New` |
| `createOpenAICompatible` (6) | ai-model.ts / server.ts (moonshot, zai-coding-plan, ollama, volcengine, custom openai), aihubmix-language-model.ts, opencode-go-provider.ts | `openaicompat.New` |
| `createOpenRouter` (3) | ai-model.ts, server.ts | `openrouter.New` |
| `@ai-sdk/provider` types (27 files) | copilot-sdk/*, claude-cli-model.ts, usage-tracking.ts, streaming-fallback.ts, multimodal-input.ts, hostedProviderTools.ts, agentExecutor.ts, native-context-management.ts | `provider.LanguageModel`, `provider.CallOptions`, `provider.StreamPart`, `provider.Content`, ... |
| `@ai-sdk/provider-utils` helpers (13 files) | copilot-sdk/* (Alma's own Copilot chat/responses models) | `providerutils` (post JSON, SSE parsing, response handlers, `GenerateID`) |

copilot-sdk/* and claude-cli-model.ts are Alma-side custom LanguageModels. They
are not part of this port; they implement `provider.LanguageModel` when they
are ported.

### `ai` core

| TS | sites | Go |
|---|---|---|
| `streamText` | server.ts (main chat loop), context-compactor.ts, support/supportService.ts, tools/agentExecutor.ts | `ai.StreamText` |
| `generateText` | 21 files (memory-service, memory-sleep-service, skill-analysis, skill-extraction, tool-analysis, toolSearch, bash-analyzer, conflictResolver, suggestion-generator, vision-model, projectCardConsult, end-resource-extractor, services/activity*, channels/*, server.ts) | `ai.GenerateText` |
| `tool`, `dynamicTool`, `jsonSchema`, `zodSchema` | ~40 tools/*.ts, mcp-client.ts | `ai.Tool`, `ai.NewToolSet`, `ai.JSONSchema`, `ai.ValidatedJSONSchema` |
| `stepCountIs`, `hasToolCall`, custom `stopWhen` | server.ts (`hasToolCall('AttemptCompletion')`) | `ai.StepCountIs`, `ai.HasToolCall`, `ai.StopCondition` |
| `wrapLanguageModel`, `LanguageModelMiddleware` | usage-tracking.ts, streaming-fallback.ts, multimodal-input.ts, tools/hostedProviderTools.ts, tools/agentExecutor.ts, server.ts | `ai.WrapLanguageModel`, `ai.LanguageModelMiddleware` |
| `NoSuchToolError`, `InvalidToolInputError`, `ToolCallRepairFunction` | toolCallRepair.ts | `ai.NoSuchToolError`, `ai.InvalidToolInputError`, `ai.RepairToolCallFunc` |
| `APICallError`, `RetryError` | server.ts, streaming-fallback.ts | `provider.APICallError`, `ai.RetryError` |
| `UIMessage`, `isToolUIPart`, `convertToModelMessages` | server.ts and the renderer | `ai.UIMessage`, `ai.UIMessagePart.IsToolUIPart()`, `ai.ConvertToModelMessages` |
| `toUIMessageStream`, `readUIMessageStream` | server.ts (`readUIMessageStream({message, stream: repairUIMessageChunks(toUIMessageStream({stream, tools, onError})), terminateOnError: false, onError})`) | `ai.ToUIMessageStream(result.Stream(), ...)`, `ai.ReadUIMessageStream` (see "UI message stream") |
| types: `ModelMessage`, `SystemModelMessage`, `UserContent`, `TextPart`, `FilePart`, `LanguageModelUsage`, `TextStreamPart`, `ToolSet`, `StepResult`, `LanguageModel` | server.ts and others | `ai.ModelMessage`, `ai.ModelPart`, `ai.Usage`, `ai.StreamPart`, `*ai.ToolSet`, `ai.StepResult`, `provider.LanguageModel` |

`streamText` options Alma passes (server.ts): model, instructions, messages,
headers, allowSystemInMessages, abortSignal (`ctx`), tools, repairToolCall,
activeTools, maxOutputTokens, stopWhen, providerOptions, onError, onAbort,
prepareStep. All are ported.

## Go API surface (package `ai`)

- `StreamText(ctx, StreamTextOptions) *StreamTextResult`: `FullStream()` /
  `Stream()` / `TextStream()` (`iter.Seq`), `Wait()`, `Err()`, `Steps()`,
  `Text()`, `FinishReason()`, `TotalUsage()`, `Response()`, `End()`.
  Callbacks `OnChunk`, `OnError`, `OnStepFinish`, `OnFinish` (the TS
  `onEnd`/`onFinish` event), `OnAbort`. Cancelling `ctx` is `abortSignal`.
- `GenerateText(ctx, GenerateTextOptions) (*GenerateTextResult, error)`.
- `CallSettings`, `PrepareStep`, `StopWhen`, `RepairToolCall`, `ActiveTools`,
  `ToolChoice`, `ProviderOptions` (passed through untouched), `MaxRetries`
  (exponential backoff 2s x2, honouring `retry-after-ms` / `retry-after`).
- `WrapLanguageModel(WrapLanguageModelOptions)`: `TransformParams`,
  `WrapGenerate`, `WrapStream`, `OverrideProvider`, `OverrideModelID`,
  `OverrideSupportedURLs`; the first middleware is outermost, as in TS.
- `Retry[T]`, `StandardizePrompt`, `ConvertToLanguageModelPrompt`,
  `AsUsage` / `AddUsage`, the error types in `errors.go`.
- UI layer: `UIMessage` / `UIMessagePart` (the exact JSON clients and
  SQLite store), `UIMessageChunk`, `ToUIMessageStream`, `ToUIMessageChunk`,
  `ReadUIMessageStream`, `ProcessUIMessageStream`, `CreateUIMessageStream`,
  `HandleUIMessageStreamFinish`, `ConvertToModelMessages`; SSE:
  `JSONToSSE`, `UIMessageStreamToSSE`, `PipeUIMessageStreamToResponse`,
  `SetUIMessageStreamHeaders`, `ParseUIMessageStream`.
- `Internal{GenerateID, GenerateCallID, Now, RetrySleep}` mirrors TS
  `_internal` and makes tests deterministic.

## Deferrals and known deviations

### Core (`ai`)

- Not ported: tool approvals (`needsApproval`, approval parts), preliminary
  tool results (async-iterable `execute`), `refineToolInput`, structured
  output (`output` / `Output.object`, `generateObject`, `streamObject`),
  `generateImage` (server.ts, async-image-generation.ts, tools/screenshot.ts),
  `embed`, `experimental_transform`, telemetry, `timeout`, sandbox,
  `wrapGatewayError`, `logWarnings`, call-settings validation, the
  `onStart` / `onStepStart` / `onLanguageModelCall*` / `onToolExecution*`
  callbacks, legacy file-id tool output.
- `toolsContext` / `runtimeContext` are rendered as `{}` in step results.
- No backpressure: the Go stream is produced eagerly into a buffer that all
  readers replay.
- The default `onError` is a no-op (TS logs to the console).
- Tool input schemas are JSON Schema. Alma's `zodSchema` tools have to supply
  their JSON Schema form; `ValidatedJSONSchema` validates the common keyword
  subset, `JSONSchema` (like TS `jsonSchema`) does not validate.
- JSON parse error text differs from V8 (`Unexpected token ...`), so cases that
  depend on it are not golden-tested.

### UI message stream

- null vs undefined: in the UI layer's `any` fields (`Input`, `Output`,
  `RawInput`, `Data`, `Metadata`, `MessageMetadata`) `nil` is undefined (key
  absent) and `ai.JSNull` is an explicit `null`.
- Streams are `iter.Seq2[T, error]`; an error is always the last element.
  `ToUIMessageStream` takes `iter.Seq[StreamPart]` (feed it `result.Stream()`).
- `ReadUIMessageStream` copies the given `Message` (TS mutates it); breaking
  out of the loop stops reading upstream (TS keeps draining). With
  `TerminateOnError` the error is yielded last, and the next snapshot write
  reports TS's "Invalid state: Controller is already closed" to `OnError`.
- Not ported: `messageMetadataSchema`, `dataPartSchemas`, `onToolCall`,
  `createUIMessageStreamResponse` / `consumeSseStream` (Go has
  `PipeUIMessageStreamToResponse`, flushing per event, instead).
- `new URL()` normalization in `ConvertToModelMessages` is approximate
  (lowercase scheme/host, `/` for an empty http(s) path).
- Message-metadata merge deep-merges plain objects only.
- `CreateUIMessageStream` runs `Execute` on a goroutine; its stream can be
  iterated once.

### Providers (shared)

- zod validation of provider options and response chunks is approximated by
  Go structs and structural checks: invalid values pass through or fail with a
  generic message, not zod's.
- A malformed chunk that makes TS throw mid-stream gives an `error` stream
  part and ends the stream in Go.
- Error bodies that don't match the provider's error schema use Go's status
  text (`Service Unavailable`) where the TS fake fetch has `""`.
- With `includeRawChunks`, an unparseable chunk has `rawValue: null` (TS:
  absent).
- `provider.ToolResultContent` drops unknown fields of unknown part types
  (TS stringifies the whole part). `ConvertToLanguageModelPrompt` rewrites the
  legacy kinds first, so models never see them.

### openai / azure

- Responses API: provider-defined/hosted tools (`web_search`, `file_search`,
  `code_interpreter`, `image_generation`, `mcp`, `computer`, `apply_patch`, ...)
  are not ported and fail with `UnsupportedFunctionalityError`; hosted
  tool-call items in responses are ignored, as are `custom_tool_call` items;
  tool-name mapping and the extra `include` entries are not ported.
- Several annotated messages in one Responses stream share one annotations
  array in TS; Go keeps one per message.
- The chat-completions mismatch error and workflow serialization are not
  ported.
- url_citation source ids and tool-call ids the upstream omits are random.
- `validateBaseURL` (whitespace-only base URL) is not ported; URL
  normalization lowercases scheme and host only.
- Azure `tokenProvider` is not ported.

### anthropic

- Server-side tools: the request side converts provider tools (Alma uses no
  `anthropic.tools.*`); server tool calls/results in responses (web
  search/fetch, code execution, MCP, tool search) are dropped; in past
  assistant messages only MCP results are converted.
- Not ported: citations/sources, `transformRequestBody` / `buildRequestUrl`,
  Skills, Files.
- Generate responses are not schema-validated; unknown blocks are skipped.
- Provider-tool args are not validated; header keys that differ only in case
  are not reconciled.

### google

- Only the Gemini language model. Not ported: embedding, image, video,
  speech, files, interactions, realtime, Vertex (provider,
  `streamFunctionCallArguments`, paygo headers).
- Provider tools have no factory functions: pass
  `provider.Tool{Type: "provider", ID: google.ToolGoogleSearch, Args: ...}`.
  Alma uses only `thinkingConfig`, `safetySettings`, `responseModalities`.

### openai-compatible / deepseek / openrouter

- openaicompat URL query params are emitted sorted.
- A source with an empty title omits `title`.
- OpenRouter's key sort approximates `localeCompare`; the URL check
  approximates `isUrl`.
- OpenRouter completion, embedding, image and video models are not ported.
