# Postmortem 466: a quit forgot the turns it cut off

**Date**: 2026-12-25
**Severity**: P1 (a long task stops at an update and nobody is told)
**Affected**: the Go server, desktop and `alma-server`, for turns run by an
external agent (ACP); every turn that had been running for over two hours
**Reported by**: 毛丁 (Discord, #general): after an update some chats do not
go on running and have to be told to continue by hand

## What happened

At start the server resumes the turns the last quit cut off. It knows them by
`chat_threads.is_generating = 1`: a turn that was cut off never got to clear
its flag.

An agent's turn does get to. The quit closes the agents first, the turn then
ends with "ACP connection closed", and its last step writes
`is_generating = 0`. Whether that write lands is a race with the database
closing:

- nothing slow to stop: the database closes at once, the write fails, the
  flag stays 1, the chat goes on at the next start;
- a Telegram channel, an MCP server that takes its time: the quit waits up to
  3 seconds for them, the write lands, and the next start says "No stuck
  generations found".

So it worked in every small test and failed for people who have channels set
up, which is why it read as "some chats".

A second hole: recovery passes over a thread whose `updated_at` is more than
two hours old, and that column is written when the turn starts. A task that
had been running for three hours was too old to resume the moment it was cut.

Node had met the first one: `keepGeneratingAcrossShutdown`
(electron/startupRecovery.ts) sets the flags again right before it closes the
database. The port to Go took over the resume (G51) and not this half, and
with Node no longer started there was nobody left to do it.

## Reproduced

The real server, a stand-in agent that starts a reply and never ends it, an
MCP server that ignores the end of its input, two chats running (one with its
`updated_at` three hours back), SIGTERM, start again:

| | flags after the quit | resumed |
|---|---|---|
| before | 0, 0 | 0 of 2 |
| after | 1, 1 | 2 of 2 |

Without the slow MCP server the old build resumed its chat too.

## Fix

server-go/internal/server/g51_keep.go: `stopServices` notes which threads
have a turn running before it stops anything. Once the server's database is
closed, and no late write can come, it flags those threads on a connection of
its own, with the time of the quit as `updated_at`. The two hours now count
from the quit. A turn the user stopped is no longer in the list, so it stays
stopped.

## Why the quits were slow

With a Telegram bot switched on, every quit took the whole three seconds
("still stopping telegram after 3s"). Telegram holds a `getUpdates` request
open for 15 seconds, and stopping the bot waits for its poll to end. The poll
did cancel its context, but the request went through `providers.NetRequest`,
which drops cancellation on purpose, as Node's `networkFetch` went on without
its caller. The poll now uses `NetRequestAbortable`; sending a message still
runs to its end. The real server with a stand-in Bot API that holds the
request: 3 s to quit before, under 1 s after. Changing the Telegram settings
restarts the bot the same way, and had waited 5 s for it.

## Not covered

A crash or a forced kill runs none of this: such a turn is still found by its
flag, and still passed over when it had started over two hours before.

## Lessons

- When a job moves to another process, list what the old one did on the way
  out as well as what it did on the way in.
- A test of shutdown needs something slow to shut down.
