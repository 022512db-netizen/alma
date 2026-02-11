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

## Tips

- Always confirm what you stored/deleted with the user
- Use `alma memory search` to find related memories before adding duplicates
- Memories are automatically injected into conversations via semantic search — you don't need to manually recall them every time
