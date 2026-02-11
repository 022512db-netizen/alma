---
name: memory-management
description: Manage Alma's memory — store, recall, and organize information the user wants remembered across conversations.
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

- **User says "remember this"** → `alma memory add "..."`
- **User asks "do you remember..."** → `alma memory search "..."`
- **User says "forget about..."** → Search, then `alma memory delete <id>`
- **Time-sensitive info** (projects, deadlines) → Store with appropriate context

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
