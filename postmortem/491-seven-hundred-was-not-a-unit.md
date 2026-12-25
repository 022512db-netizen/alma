# 491: 700 was not a unit

2026-12-25 · Discord: AlphaCat, tangcuyu

## What happened

Bash took a `timeout` in milliseconds. Models wrote seconds as often: `60` for
a minute, and the command was ended after 60 ms. 0.4.3027 read any value up to
600 as seconds. tangcuyu asked the obvious question: and a model that writes
700?

700 was 0.7 s. The fix had moved the trap, not removed it.

## Cause

- The name said no unit. The description did, but a name is read every time
  and a description is not.
- The value was guessed at by size, with the line drawn at the most seconds a
  command may have (600) and nothing for what lies between that and a
  believable number of milliseconds.
- It was guessed in one place only. The limit around every tool
  (`resolveToolTimeoutMs`, for a tool that hangs) read the raw input: 60 was
  60 ms plus 15 s of grace, so a command given a minute was still ended after
  15 seconds. No test looked at both.

## Fix

- The parameter is `timeout_ms`, from 1000 to 600000. Less than a second is
  refused, and the refusal says the unit. Nothing is guessed.
- `timeout` is no longer offered, but still read: older chats and habits write
  it. It becomes `timeout_ms` once, before the input is checked (`bashInput`,
  in Node and in Go). Under 1000 is seconds, capped at the ten minutes a
  command may have; the rest is milliseconds. Every reader after that sees one
  name and one unit, the outer limit included.
- An MCP tool's own `timeout` has the same trouble and a name we don't choose.
  The outer limit takes it as seconds under 1000 and as milliseconds from
  10000. Between them it can't tell, so the usual limit stands: that one is
  there for a tool that hangs, and too long is better than too short.

## Lessons

- A number that has a unit carries it in its name.
- When a value is reinterpreted, do it where it comes in, once. Then look for
  every other reader of the raw value.
- A guess needs an answer for the whole range, not just for the report.
