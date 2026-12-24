# 463: every agy log read from the start, every two seconds, by a chat nobody looked at

**Date**: 2026-12-25 · **Reported by**: zkydoit (Discord, with steps and the stack) · **Area**: Go server (herdr transcripts), desktop

## What was seen

A herdr chat of agy from days ago was opened: the server went from 2.5% to 8% of a core, and stayed there after going back to an Alma chat, half an hour later too. Opening a Claude chat stopped it. In 40 seconds it had read 555 different files of `~/.gemini/antigravity-cli/log`, which held 2,300, with much garbage collection.

## Why

Three things, each harmless alone:

1. **The cache of what was read was thrown away.** agy writes a log per process and never deletes one. `AgyLiveSettings` looks for the log whose process is in the conversation now, newest first, and keeps how far it read each. To bound that map it was cleared whenever it passed 2,000 entries. Past 2,000 logs it was cleared at every look, so every look read every log from the start. A conversation no process is in any more is the worst case: no log matches, so none is skipped. A new one is in the newest log and stops there, which is why it cost nothing.
2. **A log with nothing new was opened all the same**, with a 256 KB buffer made for each. That was the garbage collection.
3. **The desktop kept the chat's stream open.** `hdcLeave` ran when another agent was opened or the agents page had none to show, not when the window went to an Alma chat, home, a board or another computer's chat: those draw something else, and nobody told the store. The server read on for a chat that was not on screen.

## Fix

- `agyLogsForget` drops the entries whose file is gone from the folder just listed, and only those. The map can't outgrow the folder.
- `agyLogNow` stats first and opens only a log that has grown (on Windows it opens, since the size of a file still open may lag there, but makes no buffer).
- `hdcLeaveAway`, once a frame before anything is drawn: with a route that is not an agent's, the store stops and is kept, as on going to another agent. Going back shows it at once and catches up.

Measured with 2,300 logs of 20 KB and a conversation none of them is in:

| | one look | allocated |
|---|---|---|
| before | 532 ms | 642 MB |
| after | 10–18 ms | 1.4 MB |

`electron/herdr/agy-session.ts` had the same clear and got the same `forgetAgyLogs`. Tests: `TestAgyLogsAreReadOnce` (2,300 logs are read once, one that grows is read on, a deleted one is forgotten) and `TestHdcLeavesTheChatWhenItsPageGoes`.

## Lessons

- **"Clear the cache when it gets large" is a cliff.** Below the count it works, above it the cache does nothing and costs its upkeep. Bound a cache by what it is a cache of: drop what no longer exists, or the least recently used, never all of it.
- **Something that starts when a page shows needs its end tied to the page going, not to the next one like it opening.** The other ways out are easy to miss because nothing looks wrong on screen.
