---
name: memory-management
description: Search and manage Alma's memory and conversation history. Use when the user asks about past conversations, personal facts, preferences, or anything that requires recalling information ("你知道我...吗", "我们之前聊过...", "你还记得...", "帮我找之前说的..."). Also used to store new memories and search through archived chat threads.
allowed-tools:
  - Bash
  - Read
  - Write
---

# Memory Management Skill

Alma has a built-in memory system with semantic search. Use the `alma` CLI to interact with it.

## Commands

```bash
# List all memories
alma memory list

# Semantic search
alma memory search <query>

# Add a memory
alma memory add <content>

# Delete a memory
alma memory delete <id>

# View memory stats
alma memory stats
```

## When to Use

- **User asks anything about the past** ("你知道我喜欢什么吗", "我们之前讨论过什么", "上次说的那个方案是什么") → Search memories AND grep threads
- **User says "remember this"** → `alma memory add "..."`
- **User asks "do you remember..."** → `alma memory search "..."` + `alma memory grep "..."`
- **User says "forget about..."** → Search and delete matching memories
- **Time-sensitive info** (projects, deadlines) → Store with appropriate context

## Search Strategy

When the user asks about past information, **always try both layers**:
1. `alma memory search "<query>"` — semantic search for related concepts
2. `alma memory grep "<keyword>"` — keyword search in conversation history

If one layer returns nothing, try the other. They complement each other.

## Conversation History Search

Alma automatically archives all threads as markdown files. You can search through past conversations:

```bash
# Keyword search through all archived conversations
alma memory grep <keyword>

# Force re-archive all threads now
alma memory archive
```

Thread archives are stored in the workspace's `threads/` directory as markdown files with YAML frontmatter (threadId, title, createdAt, updatedAt, model, messageCount). Archives are auto-updated every 5 minutes.

### Two-Layer Memory

1. **Vector Memory** (`alma memory search`) — semantic search, finds conceptually related memories
2. **Conversation Archives** (`alma memory grep`) — keyword search, finds exact words/phrases in past conversations

Use vector search when the user asks vague questions ("what did we discuss about React?"). Use grep when looking for specific terms, names, or code snippets.

## Tips

- Always confirm what you stored/deleted with the user
- Use `alma memory search` to find related memories before adding duplicates
- Memories are automatically injected into conversations via semantic search — you don't need to manually recall them every time
- Use `alma memory grep` to search through conversation history when vector search doesn't find what you need
