# 464: "Activity Recorder (enabled)" came and went with the recorder's store, and took the prompt cache with it

**Date**: 2026-12-25 · **Reported by**: xinmm (Discord, from the request logs) · **Area**: Go server, Node server (turn prompt)

## What was seen

In one conversation the system prompt had the section "## Activity Recorder (enabled)" in some turns and not in others, though nobody had touched the setting. Turns resumed for a background task had it, the ones before didn't. The system prompt is the first thing in a request, so each change threw away the provider's cache of the whole conversation.

## Why

The recorder has been opt-in for a while: only `activityRecorder.enabled === true` starts it. The turn never learned that. It asked two other things:

1. **Does this process have the recorder's store?** (`!!this.activityStore`.) That says what Node happened to build since it started. Opening the activity page builds it. Go's server stops an idle Node and starts it again when needed, and a turn Go drove alone always answered no. So the answer changed under a conversation.
2. **Is the switch anything but `false`?** Left from the days the recorder was on by default. Someone who never chose got the section as soon as the store was there, and the model was told the screen was being recorded when it wasn't.

## Fix

One rule on both sides, read from the settings alone: the person switched the recorder on, and the run is not an isolated one. `activityContextOn` in Node, `activityRecorderOn` in Go, used with a Node frame and without one. The section and the activity in front of the message follow the same answer.

A turn no longer needs the process's store: it only reads the database, so Node makes one for the turn when it has none.

Tests: the same rows for both sides (`activityContextOn`, `TestActivityRecorderOn`), `TestTurnBorrowed` with the recorder on, with a frame, without one and isolated, and a leg of the contract test `TestTurnActivity` where the store is up and the switch was never touched.

## To remember

- What goes in the system prompt may depend on settings and on the conversation. It may not depend on what the process has loaded: that is not the same from one turn to the next, and here not even the same process.
- When a default changes, search for every reader of the setting. `!== false` and `=== true` agree until nobody has chosen.
