# Postmortem 469: a stop left the compaction open

**Date**: 2026-12-25
**Severity**: P1 (the chat looks stuck, and the next message waits)
**Affected**: the Go server, so every client: desktop, phones, `alma-server`
**Reported by**: tangcuyu (Discord, #bug-report): stopping a reply while the
context is being compacted leaves it stuck

## What happened

Clients put up "Compacting…" on `context_compaction_started` and take it down
on `context_compacted`, on nothing else. A stop cancels the turn's context, and
four places forgot what a compaction still owes after that.

1. **Before the turn starts.** The closing broadcast used the turn's own,
   already cancelled, context. With Node awake the frame goes through its
   socket, and the write failed with "context canceled": never closed.
2. **The same place, with Node asleep** (as shipped). The frame got out, but
   the failed summary was counted as a compaction that does not work. The
   thread's auto-compaction was switched off, without a word, by a stop.
3. **In the middle of a turn, and in the token-limit retry.** The summary call
   had no link to the turn. It ran to its end, up to minutes, holding the
   thread's compaction lock. The next message waited for that lock.
4. **An agent that compacts by itself** reports the start and the end. Stopped
   between the two, it may never report the end.

## The fix

- A stop ends the summary call, is not retried, and is not counted against the
  thread: `Suspended` and the thrash count stay as they were.
- Whatever way the code leaves after `context_compaction_started`, it sends
  `context_compacted`. A deferred close covers the error returns, such as a
  summary that cannot be saved.
- What is owed after a stop runs on `pastStop(ctx)`: the values of the turn's
  context, not its cancellation, with a time limit. A summary that was finished
  before the stop is still saved.
- The ACP host remembers which threads have an open compaction; the turn's end
  closes it.

Measured on the real server, with a summary call that takes 25 s:

| | before | after |
| --- | --- | --- |
| closed after the stop, before the turn, Node awake | not within 6 s | at once |
| auto-compaction after that stop, Node asleep | off | on |
| closed after the stop, in the middle of a turn | not within 6 s | at once |
| the next message is answered | not within 6 s (mid-turn) | 20–50 ms |

Left alone: when Node runs the compaction and only asks Go for the summary,
that call still runs to its end. An error there makes Node apply its fallback
to a turn that is already stopped.

## Lessons

- A pair of events is a promise. Write the closing one as a `defer` right after
  the opening one, not at the end of the happy path.
- After a cancel, "ctx" is the wrong context for the clean-up. Search for
  broadcasts and writes that come after a call that can be cancelled.
- "It failed" and "it was stopped" are different results. Anything that learns
  from failures (a breaker, a back-off, a suspend flag) has to ask which.
- Test with Node awake and asleep. The same bug showed itself differently in
  each, and either run alone would have missed half of it.

Related: 337, 412.
