package app

// T3Code shows how long each subagent has been at it (AgentElapsed): a
// clock that ticks while it works and stops when it is done. Alma's Task
// card said only "Running", so a subagent stuck for ten minutes read the
// same as one that just started. ux32TaskElapsed puts the clock beside the
// badge:
//
//   - it starts at the first run's start (subagent-<task>-<ms>);
//   - it ticks each second while the task runs;
//   - when done it holds the task's own duration if the output has one,
//     else the moment this window saw it finish; a task finished before
//     the window opened, with no duration, shows none rather than a guess.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// ux32Ends is when a task this window watched stopped running (ms).
var ux32Ends = map[string]int64{}

// ux32TaskElapsed is the clock's text, "" for none, and arms the next
// tick while it runs.
func ux32TaskElapsed(c *ui.Context, key string, startMs int64, running bool, durationMs float64) string {
	text, next := ux32Clock(key, startMs, nowMs(), running, durationMs)
	if next > 0 {
		c.After(next)
	}
	return text
}

// ux32Clock is ux32TaskElapsed at now (ms), with the wait to the next tick
// (0 when it does not tick).
func ux32Clock(key string, startMs, now int64, running bool, durationMs float64) (string, time.Duration) {
	if running {
		if startMs <= 0 {
			return "", 0
		}
		ux32Ends[key] = -1 // seen running
		return fmtElapsed((now - startMs) / 1000), time.Duration(1000-(now-startMs)%1000) * time.Millisecond
	}
	if durationMs > 0 {
		return fmtElapsed(int64(durationMs / 1000)), 0
	}
	end, seen := ux32Ends[key]
	if !seen || startMs <= 0 {
		return "", 0
	}
	if end < 0 {
		end = now
		ux32Ends[key] = end
	}
	return fmtElapsed((end - startMs) / 1000), 0
}
