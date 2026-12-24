# 488: A window picked for one chat was every chat's

2026-12-25 · Discord: tangcuyu

## What happened

The composer's gauge has a "Context window" row. A size picked there, in one
chat, was then in force in every chat on that model. The row sits on the open
chat's own card, next to that chat's token count, so it reads as the chat's.

## Cause

There was only one place to keep a window: the model
(`availableModels[].capabilityOverrides.contextWindow`). The card was built
for someone who wanted just that (a window that stays for every new chat), and
nothing on it said the pick went further than the chat.

## Fix

A chat can have its own window, kept in its metadata:

    "contextWindows": { "<providerId>:<modelId>": tokens }

`0` is Auto for this chat, whatever the model is set to. No entry: the chat
follows the model. It is kept per model, so switching the chat's model and
back finds each one's.

- The server lays it over the provider's row in one place (`ForChat` in
  server-go/internal/providers/chatwindow.go, `providerForChat` in
  electron/chat-context-window.ts). The gauge, compaction and a Claude Code
  agent's auto-compact window read the row, so they follow without knowing.
- What the provider itself refused still caps it (`EffectiveContextWindow`).
- A branch keeps its source's windows.
- The card's chips set the chat's. While it differs from the model's, "Use for
  all chats" puts it on the model, as before.
- The metadata write merges top-level keys only: the client sends the whole
  map.

## Lessons

- A setting on one thing's card is taken for that thing's. If it reaches
  further, say so there or keep it where it looks like it is.
- `sbThreadMeta` is read for every row of the sidebar on every frame. Taking
  the address of its result (`json.Unmarshal(raw, &m.field)`) puts it on the
  heap on cached reads too; TestThreadVisibilityAndFooterListsCachedZeroAlloc
  caught it.
- The gauge answers a fixed 0 / 128000 for a chat with no messages; a test of
  the window needs a message first.

## Tests

`TestForChat`, `TestWithChatWindow`, `TestG357GaugeCompactWindow`,
`TestCtChatContextWindow` and `TestCtChatContextWindowCompacts` (Node, Go, Go
with Node asleep), electron/chat-context-window.test.ts,
`TestCVWindowIsTheChatsOwn`.
