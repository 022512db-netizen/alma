---
name: thread-management
description: Manage chat threads — create, list, switch, delete, and search conversations. Use when users want to organize their chats.
allowed-tools:
  - Bash
---

# Thread Management Skill

Manage Alma chat threads via the local API.

## List Threads

```bash
alma threads 20
# Or via API for more detail:
curl -s http://localhost:23001/api/threads?limit=20 | jq '.[] | {id, title, model, updatedAt}'
```

## Create a New Thread

```bash
curl -s -X POST http://localhost:23001/api/threads -H 'Content-Type: application/json' -d '{
  "title": "Thread Title",
  "model": "providerId:modelName"
}'
```

## Delete a Thread

```bash
curl -s -X DELETE "http://localhost:23001/api/threads/THREAD_ID"
```

## Read Thread Messages

```bash
curl -s "http://localhost:23001/api/threads/THREAD_ID/messages?limit=20" | jq '.[] | {role, text: (.parts[]? | select(.type=="text") | .text)[:200]}'
```

## Search Across Threads

```bash
# Full-text search (if FTS is enabled)
curl -s "http://localhost:23001/api/threads/search?q=QUERY&limit=10" | jq '.[] | {threadId, title, snippet}'
```

## Tips

- Use `alma threads` for a quick overview
- When creating threads for the user, give them descriptive titles
- Always confirm before deleting threads
