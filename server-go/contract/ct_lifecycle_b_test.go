//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Lifecycle slice B (PLAN.md "Lifecycle slicing"): Go owns the generation
// registry entries and Node's activeGenerations is a mirror every reader
// reaches through genMirrorRead. Two goldens, recorded in node mode before
// the slice, pin the two windows where the entry changes hands without a
// stream: the retry shell's backoff and a Go turn's finalize window.

func lifecycleBGenInGo() bool { return b24Turns() && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1" }

// lifecycleBLog: in TURNS mode with the slice on, a read Go answered only
// because it owns the entry (needle) is logged at least once and no
// [GenRegistry] read for tid disagreed; with the kill switch (or outside
// TURNS), Node answers such reads and nothing says [GenRegistry].
func lifecycleBLog(t *testing.T, from int, tid, needle string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	if !lifecycleBGenInGo() {
		if k := b27Count(t, from, "[GenRegistry] "); k > 0 {
			t.Errorf("mode %s (ALMA_NODE_GEN_REGISTRY=%q): %d [GenRegistry] line(s)", ctServer(), os.Getenv("ALMA_NODE_GEN_REGISTRY"), k)
		}
		return
	}
	eventually(t, 15*time.Second, needle, func() bool { return b27Count(t, from, needle) > 0 })
	if k := b27Count(t, from, "[GenRegistry] ", tid, "DISAGREES"); k > 0 {
		t.Errorf("thread %s: %d [GenRegistry] DISAGREES line(s)", tid, k)
	}
}

// TestCtLifecycleStopDuringRetry (golden lifecycle-stop-retry): every
// attempt answers 503, so the provider client's own retries (2) give up and
// the turn's retry shell backs off (1 s) with a new controller. A user stop
// in that backoff ends the turn: no further provider request, no
// generation_error, the user row on the path, and the stop's own end state.
func TestCtLifecycleStopDuringRetry(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	const tag = "ct-lcb-retrystop"
	llm.On(tfStream(tag), mockllm.Reply{Status: 503, ErrorMessage: "ct-lcb overloaded"})
	sent := func() int {
		n := 0
		for _, q := range llm.Requests() {
			if q.IsGeneration() && strings.Contains(q.LastUserText(), tag) {
				n++
			}
		}
		return n
	}
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, tag)
	eventually(t, 60*time.Second, "three 503s", func() bool { return sent() >= 3 })
	if b24HasLog(t) {
		eventually(t, 15*time.Second, "the retry shell's backoff", func() bool {
			return b27Count(t, from, "[RETRY] Waiting ") > 0
		})
	} else {
		time.Sleep(300 * time.Millisecond)
	}
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.ws.waitFor(smark, 15*time.Second, "thread_generating false", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
	})
	tfIdle(t, c, tid)
	// Past the backoff: a retry would have sent its request by now.
	time.Sleep(2500 * time.Millisecond)
	r.line("stop during the retry backoff")
	r.project(mark, tid)
	r.rows(tid)
	r.line("  provider requests " + itoa(sent()))
	if b24HasLog(t) {
		eventually(t, 15*time.Second, "the retry shell gave up", func() bool {
			return b27Count(t, from, "[RETRY] Generation stopped or superseded during backoff — not retrying (thread: "+tid+")") == 1
		})
	}
	lifecycleBLog(t, from, tid, "[GenRegistry] stop thread "+tid+": Go's entry")
	b31NoWarn(t, from, tid)
	goldenCompare(t, "lifecycle-stop-retry.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleSupersedeInFinalize (golden lifecycle-supersede-finalize):
// an edit of the second user message lands while the second turn is in its
// finalize window (go mode: Go holds the window, "ct-hold-finalize"; the
// other modes send it once the turn completed, which is what the window
// makes of it). The second turn completes, untouched: no stop, no bare
// thread_generating:false between it and the edit's turn beyond its own
// completion; the edit replaces the second exchange and answers.
func TestCtLifecycleSupersedeInFinalize(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	llm.On(tfStream("ct-lcb-fin-first"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-lcb-fin-held"), mockllm.Reply{Text: "held reply"})
	llm.On(tfStream("ct-lcb-fin-new"), mockllm.Reply{Text: "edited reply"})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-lcb-fin-first")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	from := b25LogLen(t)
	mark = generate(t, ws, tid, model, "ct-lcb-fin-held ct-hold-finalize")
	held := b24Turns() && b24HasLog(t)
	if held {
		eventually(t, 30*time.Second, "held finalize window", func() bool {
			return b27Count(t, from, ": finalize window held ") > 0
		})
	} else {
		ws.waitFor(mark, 30*time.Second, "second turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
	}
	ids, rows := tfRows(t, c, tid)
	u2 := ""
	for _, id := range ids {
		if dig(rows[id], "message", "role") == "user" {
			u2 = id
		}
	}
	emark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u2,
		"userMessage": tfUser("ct-lcb-fin-new"), "enabledMCPServerIds": []any{}})
	eventually(t, 60*time.Second, "edit's turn answered", func() bool {
		if b24Generating(t, c, tid) {
			return false
		}
		_, rows := tfRows(t, c, tid)
		return strings.Contains(string(mustJSON(rows)), "edited reply")
	})
	_ = emark
	tfIdle(t, c, tid)
	time.Sleep(700 * time.Millisecond)
	b27Chain(t, c, tid)
	r.line("edit of the second message during its turn's finalize window")
	r.project(mark, tid)
	r.rows(tid)
	lifecycleBLog(t, from, tid, "[GenRegistry] ")
	b31NoWarn(t, from, tid)
	goldenCompare(t, "lifecycle-supersede-finalize.golden.txt", r.lines)
	b28Clean(t)
}
