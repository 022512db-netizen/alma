---
name: programmatic-tools
description: Orchestrate many tool calls efficiently by writing code instead of calling tools one-by-one. Use when a task needs looping over items, filtering/aggregating large tool results, chaining dependent calls, or stopping early — e.g. "check all N files", "find which of these are X", "summarize results across many lookups".
allowed-tools:
  - run_script
  - Bash
always-inject: true
---

# Programmatic Tool Calling

When a task needs **3+ tool calls, a loop, filtering/aggregating large results, or chained/conditional calls**, prefer the `run_script` tool over calling tools one at a time — it's far cheaper because intermediate tool results stay in the sandbox and only your `console.log` output returns to you.

Inside `run_script` you have: `await almaTool(name, args)` (call any tool), `await listTools()` (returns an **array** of `{ name, description, inputSchema }` — e.g. `(await listTools()).find(t => t.name === 'Task')`), `sh(cmd)`, `alma(subcmd)`.

Rule: do the looping/filtering in code and `console.log` only the final result.
