# PM-088: Telegram Conversation History Lost Due to Stale Message ID False Positive

## Incident
Users on Telegram experienced random conversation history loss — the bot would suddenly send "🔄 对话记录已重置，请重新发送消息~" and forget everything discussed previously.

## Root Cause

### Two bugs compounded:

**Bug 1: Overly broad error detection (false positives)**

```typescript
// OLD — checked the ENTIRE formatted error including request body, stack traces, etc.
const isStaleMessageError = rawError.includes('not found') && rawError.includes('msg_');
```

`formatGenerationError()` dumps everything: error message, stack trace, `requestBodyValues` (full message history), `responseBody`, nested causes. So:
- `"not found"` could match any 404/model error
- `"msg_"` could match message content or any field in the request body

Many unrelated API errors accidentally triggered this detection.

**Bug 2: Overly aggressive recovery (deleting all messages)**

When triggered, the handler deleted ALL messages in the thread from SQLite, wiping the entire conversation history.

### Underlying mechanism (Responses API item references)

OpenAI Responses API returns items with `msg_xxx` IDs. The Vercel AI SDK stores these in `providerMetadata.openai.itemId` on UIMessage parts. On subsequent requests with `store: true`, the SDK sends `{ type: "item_reference", id: "msg_xxx" }` instead of full content. When OpenAI purges stored items, the API returns "msg_xxx not found".

**Affected providers**: aihubmix (gpt-5*), GitHub Copilot (responses mode), Azure OpenAI (isResponseAPI), custom providers (openai-responses format).

## Fix

### 1. Tightened detection
- Only check the **first line** of the error (not the full dump with request body)
- Use precise regex: `/\bmsg_[a-zA-Z0-9]+\b.*not found|not found.*\bmsg_[a-zA-Z0-9]+\b/i`

### 2. Strip stale IDs instead of deleting messages
- Walk all UIMessage parts in the thread
- Remove `providerMetadata.*.itemId` and `providerOptions.*.itemId`
- This forces the SDK to send full message content instead of `item_reference` on next request

### 3. Auto-retry with loop protection
- After stripping stale IDs, automatically retry the generation (user doesn't need to resend)
- Max 1 retry per thread (60s cooldown). If retry still fails, show normal error without deleting history.

## Key Files
- `electron/channels/message-bridge.ts` — `handleGenerationError()`
- `node_modules/@ai-sdk/openai/dist/index.mjs` — `item_reference` logic (line ~2777)

## Lessons Learned
- Never check full formatted error strings for pattern matching — they contain request/response bodies
- Recovery mechanisms should be minimal (strip stale data) not maximal (delete everything)
- Always add retry guards to prevent infinite loops
