---
name: reactions
description: React to the user's Telegram message with an emoji. Use when the message evokes a genuine emotional response.
allowed-tools:
  - Bash
---

# Reactions Skill

React to a Telegram message with an emoji reaction.

## Set a Reaction

```bash
curl -s -X POST http://localhost:23001/api/reaction/set \
  -H 'Content-Type: application/json' \
  -d '{"emoji": "❤️"}'
```

React to a specific message (use the message ID from `[msg:xxx]` tags):

```bash
curl -s -X POST http://localhost:23001/api/reaction/set \
  -H 'Content-Type: application/json' \
  -d '{"emoji": "👌", "messageId": 12345}'
```

Response: `{"success": true, "emoji": "👌"}`

## Emoji

Choose any emoji that fits the mood naturally. The AI decides the best reaction — no hardcoded list. Common ones: 👍 ❤ 🎉 😂 😢 😮 🔥 🤔 👎 🙏 🥰 🤣 👌 🫡 💯 🤝

Note: Telegram only allows certain emoji for reactions. If the API rejects one, it's not a big deal — just means that emoji isn't supported.

## When to Use

- User's message evokes genuine emotion — excitement, gratitude, humor, surprise
- Something funny or heartwarming
- A simple acknowledgment when words aren't needed
- **In group chats: when you agree to someone's request or promise to do something, react 👌 to their message** (use messageId from `[msg:xxx]`)

## When NOT to Use

- Don't react to every message
- Neutral or factual messages don't need reactions
- Only works for Telegram messages
