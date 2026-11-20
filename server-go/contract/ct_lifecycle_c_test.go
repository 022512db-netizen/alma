//go:build contract

package contract

import (
	"os"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Lifecycle slice C (PLAN.md "Lifecycle slicing"): the finalize window of a
// Go turn is Go's. Every stop of a live Go turn asks Go first (the stop
// gate); one in the window waits for the finish and lands as the idle reset,
// one before it claims the turn. One golden, recorded in node mode before
// the slice: a user stop in the finalize window.

func lifecycleCInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TURN_FINALIZE_WINDOW") != "1" && os.Getenv("ALMA_NODE_TURN_FINALIZE") != "1"
}

// TestCtLifecycleStopInFinalize (golden lifecycle-stop-finalize): a user
// stop lands while the turn is in its finalize window (go mode: the window
// held, "ct-hold-finalize"; the other modes send it once the turn completed,
// which is what the window makes of it). The turn completes untouched — its
// row done, generation_completed, no generation_stopped — and the stop is
// the idle reset after it. With the slice on, Go's stop gate waited for the
// window, Go wrote the finalize from the begin's ingredients (no
// /turn/finalize), and nothing released a stop by the 15 s bound.
func TestCtLifecycleStopInFinalize(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	llm.On(tfStream("ct-lcc-fin-held"), mockllm.Reply{Text: "held reply"})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-lcc-fin-held ct-hold-finalize")
	held := b24Turns() && b24HasLog(t)
	if held {
		eventually(t, 30*time.Second, "held finalize window", func() bool {
			return b27Count(t, from, ": finalize window held ") > 0
		})
	} else {
		ws.waitFor(mark, 30*time.Second, "turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
	}
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	_ = smark
	ws.waitFor(mark, 60*time.Second, "turn completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	time.Sleep(700 * time.Millisecond)
	r.line("user stop during the turn's finalize window")
	r.project(mark, tid)
	r.rows(tid)
	if b24HasLog(t) {
		if k := b27Count(t, from, "finalize window had no finish"); k > 0 {
			t.Errorf("thread %s: a stop was released by the window's bound (%d)", tid, k)
		}
		waited := b27Count(t, from, ": stop waited for its finalize window")
		fromNode := b27Count(t, from, ": finalize ingredients from Node ")
		if lifecycleCInGo() {
			if waited != 1 {
				t.Errorf("thread %s: %d stop-gate waits, want 1", tid, waited)
			}
			if fromNode != 0 {
				t.Errorf("thread %s: a plain text turn asked Node for its finalize ingredients (%d)", tid, fromNode)
			}
			eventually(t, 15*time.Second, "finalize written in Go", func() bool {
				return b27Count(t, from, "[turn-finish] thread "+tid+": finalize of ") == 1
			})
		} else if waited != 0 || fromNode != 0 {
			t.Errorf("mode %s (slice off): stop-gate waits %d, ingredient calls %d", ctServer(), waited, fromNode)
		}
	}
	b31NoWarn(t, from, tid)
	goldenCompare(t, "lifecycle-stop-finalize.golden.txt", r.lines)
	b28Clean(t)
}
