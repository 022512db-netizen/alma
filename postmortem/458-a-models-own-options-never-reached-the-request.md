# 458: a model's own options, Extra Body and headers never reached the chat request

**Date:** 2026-12-24
**Reported by:** 小布haly (Discord, #bug-report)
**Area:** `electron/turn-provider-options.ts`, `electron/server.ts`, `server-go/internal/turns/{provideropts,runner,rawcustom}.go`

## What happened

On a custom provider with the Chat Completions format, a model set to
`{"enable_thinking": false}` kept thinking. The settings were saved and the log
said the options were merged, but the request on the wire had neither them nor
the model's Extra Body.

## Causes

1. **Options under a key nobody reads.** The turn wrapped flat options into
   `openai`. The OpenAI-compatible SDK reads its options only under the name it
   was created with (the provider's name up to the first dot). Moonshot,
   Volcengine, Z.ai, Ollama, OpenCode Go and OpenAI-compatible plugins had the
   same fault one level up: their flat options stayed at the top level. The
   example the settings page itself shows, `{"thinking": {"type": "disabled"}}`,
   was among those dropped.
2. **Two ways to build the same model.** Extra Body and the model's own headers
   were applied where utility calls build a raw model, not where a chat turn
   does.

## Fix

- User options go to the key the provider's SDK reads, as well as the one they
  went to before. `{"openai": {...}}` is copied there too; an explicit block
  under the provider's own key wins.
- Names only the Responses API has (`store`, `include`, `reasoningSummary`,
  `promptCacheKey`, `contextManagement`) are left out of a Chat Completions
  body: strict gateways answer unknown fields with a 400.
- Extra Body and model headers are helpers shared by both ways, in Node
  (`electron/model-overrides.ts`) and Go (`modelHeaders`, `withModelExtraBody`),
  for all three API formats.

## Lessons

- "Merged options" in a log says nothing about the request. The test that
  matters reads the HTTP body: `TestCustomChatSendsModelOverrides`.
- A setting that acts on "every request" needs one place that builds requests,
  or a test per place.
