---
name: programmatic-tools
description: Orchestrate many tool calls efficiently by writing code instead of calling tools one-by-one. Use when a task needs looping over items, filtering/aggregating large tool results, chaining dependent calls, or stopping early — e.g. "check all N files", "find which of these are X", "summarize results across many lookups".
allowed-tools:
  - run_script
  - Bash
always-inject: true
---

# Programmatic Tool Calling (run_script)

`run_script` runs a short JS/TS program in a sandbox that can call your other tools
as functions. It works with **every** model. Reach for it whenever you would
otherwise call the same tool many times, or pull a large tool result into context
just to filter it down.

## Why it saves tokens and time

When you call a tool directly, its **entire** result enters your context and you
must be re-sampled before the next call. Inside `run_script`, intermediate tool
results stay in the sandbox — **only what you `console.log` comes back to you**.
So 50 lookups + a filter become one cheap step that returns a few lines.

## How to use it

Inside the program you have:

- `await almaTool(name, argsObject)` — call any available tool, returns its result
- `await listTools()` — discover tool names + JSON schemas at runtime
- `sh(cmd)` — run a shell command, returns stdout
- `alma(subcmd)` — run the `alma` CLI, e.g. `alma("browser tabs")`

**Always print only the final answer.** Do the looping, filtering, and aggregation
in code.

## Examples

Filter across many items (returns only the matches):

```js
const files = await almaTool('Glob', { pattern: 'src/**/*.ts' });
const hits = [];
for (const f of files) {
  const text = await almaTool('Read', { file_path: f });
  if (text.includes('TODO')) hits.push(f);
}
console.log(JSON.stringify(hits));
```

Aggregate and decide in code (returns one line, not raw data):

```js
const regions = ['West', 'East', 'Central'];
const totals = {};
for (const r of regions) {
  const rows = JSON.parse(await almaTool('query_db', { region: r }));
  totals[r] = rows.reduce((s, x) => s + x.revenue, 0);
}
const top = Object.entries(totals).sort((a, b) => b[1] - a[1])[0];
console.log(`Top region: ${top[0]} ($${top[1]})`);
```

Early termination (stop as soon as you find a healthy endpoint):

```js
for (const ep of ['us-east', 'eu-west', 'apac']) {
  const status = await almaTool('check_health', { endpoint: ep });
  if (status === 'healthy') { console.log(ep); break; }
}
```

## When NOT to use it

- A single tool call with a small result — just call the tool directly.
- You need the user to see/approve each step interactively.

## Notes

- Tool calls made from the sandbox still go through each tool's own permission
  checks (a dangerous Bash command is still gated).
- If a tool returns JSON as a string, `JSON.parse` it before processing.
- Don't know a tool's arguments? Call `await listTools()` first.
