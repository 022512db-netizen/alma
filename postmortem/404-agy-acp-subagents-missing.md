# 404 — agy's subagents missing from the Subagents panel (ACP)

**Date:** 2026-12-23 · **Reported by:** Kotori0629 (Discord) · **Fixed in:** 0.4.2998

## What happened

With Antigravity (agy) as an ACP provider, an agent that launched several
subagents showed none of them in the Subagents panel on the right. Claude
Code over ACP was fine.

## Cause

- The panel lists tool calls named Task/Agent, or ones whose input has
  `subagent_type` and `prompt`. agy's call is `invoke_subagent` with
  `Role` / `TypeName` / `Prompt`.
- Node folded an older agy's subagents (`electron/acp-agy-subagents.ts`,
  postmortem 341). That fold was never carried over when ACP hosting moved to
  Go, and no test failed for it.
- agy 1.6.3 changed too: the launch is reported *completed* about 10 ms after
  it starts, and nothing of the subagent's own work is sent over ACP. The old
  fold, which went by `<uuid>:<n>` call ids, would not have worked on it.

## Fix

`server-go/internal/acpsession/agysubagents.go`: each launch becomes a Task
that stays open while the subagent works. What it does is read from the files
agy keeps for it (`brain/<conversation>/.system_generated/`): its calls are
nested under the Task, and its report to the parent closes the Task. What is
still open when the turn ends well is completed with it. An older agy that does
forward its subagents' calls has them nested by id, with no files read.

## Lessons

- A port is checked against the list of special cases in the old code, per
  agent, not only against the shared path.
- "completed" from an agent means the *call* returned. For a launch it says
  nothing about the work it launched.
- Record a real session of the current agent version before writing the fix;
  the shape assumed from the old code was two versions out of date.
