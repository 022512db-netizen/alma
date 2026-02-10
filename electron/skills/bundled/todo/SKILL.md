---
name: todo
description: Manage a structured task list for coding sessions. Track progress on complex multi-step tasks. Shows real-time progress to the user.
allowed-tools:
  - Bash
---

# Todo Skill

Create and manage a structured task list for your current session.

## Write/Update Todos

```bash
curl -s -X POST http://localhost:23001/api/todos \
  -H 'Content-Type: application/json' \
  -d '{
    "todos": [
      {"content": "Fix authentication bug", "activeForm": "Fixing authentication bug", "status": "in_progress"},
      {"content": "Add unit tests", "activeForm": "Adding unit tests", "status": "pending"},
      {"content": "Update documentation", "activeForm": "Updating documentation", "status": "pending"}
    ]
  }'
```

## Read Current Todos

```bash
curl -s http://localhost:23001/api/todos | jq '.todos'
```

## Task States

- **pending** — Not yet started
- **in_progress** — Currently working on (limit to ONE at a time)
- **completed** — Task finished successfully

## When to Use

1. Complex multi-step tasks (3+ steps)
2. User provides multiple tasks
3. User explicitly requests a todo list
4. Non-trivial tasks requiring careful planning

## When NOT to Use

1. Single, straightforward tasks
2. Trivial tasks completable in <3 steps
3. Purely conversational or informational requests

## Important Rules

- Each todo needs both `content` (imperative: "Fix bug") and `activeForm` (continuous: "Fixing bug")
- Exactly ONE task should be `in_progress` at any time
- Mark tasks `completed` IMMEDIATELY after finishing — don't batch
- ONLY mark completed when FULLY accomplished (no partial, no failing tests)
- Every update sends the FULL list (this is a replace operation, not append)
