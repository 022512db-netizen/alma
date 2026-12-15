package app

import (
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdcStepsSpans is how long each run of steps in items[from:to] took (the
// runs hdcStepGroups makes of that window), by the id of the run's first
// item; the items around the window still give the ends: from the item before it (the person's message, or
// the agent's words before the calls) to the agent's next words — or, with
// none after it, to the run's last call. A run with neither end known, or
// one longer than a working day (an agent left with a call open overnight),
// has none. iOS AgentChatGroup.span and Android's do the same.
func hdcStepsSpans(items []herdr.ChatItem, from, to int) map[string]time.Duration {
	var out map[string]time.Duration
	for i := from; i < to; {
		if !hdcStepHead(items[i]) {
			i++
			continue
		}
		j := i + 1
		for j < to && hdcStepHead(items[j]) {
			j++
		}
		if d := hdcStepsSpan(items, i, j); d > 0 && hdcIsStepsGroup(items[i:j]) {
			if out == nil {
				out = map[string]time.Duration{}
			}
			out[items[i].ID] = d
		}
		i = j
	}
	return out
}

// hdcStepsSpan is the span of the run items[from:to].
func hdcStepsSpan(items []herdr.ChatItem, from, to int) time.Duration {
	var start time.Time
	for k := from - 1; k >= 0; k-- {
		if items[k].Kind != herdr.KindRecap {
			start = items[k].Time
			break
		}
	}
	end := items[to-1].Time
	for k := to; k < len(items); k++ {
		if items[k].Kind == herdr.KindRecap {
			continue
		}
		if items[k].Kind == herdr.KindAssistant && !items[k].Time.IsZero() {
			end = items[k].Time
		}
		break
	}
	if start.IsZero() || end.IsZero() {
		return 0
	}
	d := end.Sub(start).Round(time.Second)
	if d < time.Second || d > 12*time.Hour {
		return 0
	}
	return d
}
