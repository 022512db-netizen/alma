# 483: a swarm outlived its archived main chat

**Date:** 2026-12-25. **Reported by** 8ugMak1r (Discord, #bug-report):
archiving a herdr main chat that runs a swarm leaves its child chats open.

## What happened

Archiving is per chat: `POST /api/herdr/archive {pane}` files one pane's
session and closes its tab. The swarm service was never told. So the workers,
drawn under the main chat's row until then, turned into rows of their own and
kept running, and the swarm stayed live: a post naming a stopped worker would
have started that worker again.

## Fix

- `swarm.Service.Retire(pane)`: the swarm that pane coordinates is marked done
  and its workers are out of it, so no post starts one again. Returns their
  panes.
- The archive route calls it once the main chat is archived (a chat that can't
  be archived ends nothing), then `archiveCrew` files the workers' chats one
  after another in the background. One after another, because each asks whether
  it is its workspace's last tab, and the snapshot has to show the tab before
  it as closed.
- Left open: a worker sharing its tab with another pane, and one whose agent
  can't open its session again (a shell, no session id yet).
- The automatic archive of long idle chats still takes one chat at a time and
  ends no swarm.

## Lesson

Rows drawn as one group are taken for one thing. When the list nests chats
under another, check each action on the parent row: does it leave the children
in a state that makes sense without it?
