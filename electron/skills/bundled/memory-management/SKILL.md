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

## Store a Memory

```bash
# Via the Alma API
curl -s -X POST http://localhost:23001/api/memories -H 'Content-Type: application/json' -d '{
  "content": "User prefers dark mode",
  "metadata": {"source": "manual", "importance": 0.8, "durability": "permanent"}
}'
```

## Search Memories

```bash
# Semantic search
curl -s "http://localhost:23001/api/memories/search?q=user+preferences&limit=5" | jq '.[] | {content, score}'
```

## List Recent Memories

```bash
curl -s "http://localhost:23001/api/memories?limit=10" | jq '.[] | {id, content, createdAt}'
```

## Delete a Memory

```bash
curl -s -X DELETE "http://localhost:23001/api/memories/MEMORY_ID"
```

## When to Use

- **User says "remember this"** → Store with `durability: "permanent"`
- **User asks "do you remember..."** → Search memories
- **User says "forget about..."** → Search and delete matching memories
- **Time-sensitive info** (projects, deadlines) → Store with `durability: "temporary"`

## Tips

- Always confirm what you stored/deleted with the user
- Use semantic search to find related memories before adding duplicates
- Set appropriate importance (0-1) — preferences and identity are high, casual facts are lower
