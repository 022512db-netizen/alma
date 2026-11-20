//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// lifecycleD5InGo: a Go turn whose end state Go wrote leaves settleTurnEnd
// (the late-steer follow-up, the safety net) to Go.
func lifecycleD5InGo() bool {
	return lifecycleD2InGo() && os.Getenv("ALMA_NODE_TURN_SETTLE") != "1"
}

// TestCtLifecycleLateSteer (golden lifecycle-late-steer): a steer sent after
// the turn's last steering check, while its finish is held (ct-hold-finish,
// in Node's attempt loop and in Go's turn alike). The turn cannot fold it:
// its end state goes out, then settleTurnEnd starts one follow-up turn from
// history that answers the steer. Lifecycle slice D5: Go decides the
// follow-up and sends it as a generate_response; the broadcasts and rows
// are Node's. Recorded in node mode twice.
func TestCtLifecycleLateSteer(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-late")
	llm.On(tfStream(r.tag+"-base"), mockllm.Reply{Text: "a late base reply", Usage: lcdUsage})
	llm.On(tfStream(r.tag+"-in"), mockllm.Reply{Text: "a late steer reply", Usage: lcdUsage})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag+"-base ct-hold-finish")
	r.waitAppend(mark, r.tid, "reply")
	// The reply streamed is not yet past the step's steering check: the steer
	// goes once the finish is held (Node's or Go's line), else it may fold.
	if b24HasLog(t) {
		eventually(t, 10*time.Second, "finish held", func() bool { return b27Count(t, from, "finish held") > 0 })
	} else {
		time.Sleep(500 * time.Millisecond)
	}
	const text = "ct-lcd-late-in now"
	tfSend(ws, "steer_generation", map[string]any{"threadId": r.tid, "model": model, "userMessage": tfUser(text), "enabledMCPServerIds": []any{}})
	eventually(t, 30*time.Second, "late steer answered", func() bool {
		if b24Generating(t, r.c, r.tid) {
			return false
		}
		ids, rows := tfRows(t, r.c, r.tid)
		return len(ids) == 4 && strings.Contains(string(mustJSON(rows[ids[3]])), "steer reply")
	})
	tfIdle(t, r.c, r.tid)
	time.Sleep(1500 * time.Millisecond)
	r.line("late steer")
	r.project(mark)
	r.rows(r.tid)
	r.line("  provider requests " + itoa(r.requests(llm)))
	if b24HasLog(t) && b24Turns() {
		b27Lines(t, from, 1, "[Steering] 1 steering message(s) left at turn end; starting follow-up turn for thread "+r.tid)
		settled := "[turn-finish] thread " + r.tid + ": turn end settled by Go (follow-up turn from Go)"
		if lifecycleD5InGo() {
			b27Lines(t, from, 1, settled)
			b27Lines(t, from, 1, "[Steering] thread "+r.tid+": follow-up turn started from Go")
		} else if k := b27Count(t, from, "[turn-finish] thread "+r.tid+": turn end settled by Go"); k != 0 {
			t.Errorf("thread %s: %d turn end(s) settled by Go with it left to Node", r.tid, k)
		}
	}
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-late-steer.golden.txt", r.lines)
	b28Clean(t)
}
