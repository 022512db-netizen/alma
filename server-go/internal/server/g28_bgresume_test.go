package server

import (
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type bgFake struct {
	b       *bgResumes
	now     time.Time
	idle    bool
	busy    bool
	gone    bool
	timers  []*bgTimer
	toNode  []string
	resumed [][]string
	inGo    bool
}

type bgTimer struct {
	d       time.Duration
	f       func()
	stopped bool
}

func newBgFake() *bgFake {
	f := &bgFake{now: time.Unix(1000, 0), idle: true}
	f.b = &bgResumes{
		nodeIdle: func() bool { return f.idle },
		busy:     func(string) bool { return f.busy },
		exists:   func(string) bool { return !f.gone },
		toNode:   func(c bgCompletion) { f.toNode = append(f.toNode, c.ID) },
		resume: func(_ string, items []bgCompletion) bool {
			if !f.inGo {
				return false
			}
			var ids []string
			for _, c := range items {
				ids = append(ids, c.ID)
			}
			f.resumed = append(f.resumed, ids)
			return true
		},
		now: func() time.Time { return f.now },
		after: func(d time.Duration, fn func()) func() {
			t := &bgTimer{d: d, f: fn}
			f.timers = append(f.timers, t)
			return func() { t.stopped = true }
		},
	}
	return f
}

// fire runs the last timer scheduled.
func (f *bgFake) fire(t *testing.T, want time.Duration) {
	t.Helper()
	if len(f.timers) == 0 {
		t.Fatal("no timer")
	}
	tm := f.timers[len(f.timers)-1]
	if tm.d != want {
		t.Fatalf("timer %v, want %v", tm.d, want)
	}
	f.now = f.now.Add(tm.d)
	tm.f()
}

func bgDone(id string, extra map[string]any) nodebridge.TurnBashRequest {
	c := map[string]any{"threadId": "th", "kind": "shell", "id": id, "label": "sleep 1", "ok": true}
	for k, v := range extra {
		c[k] = v
	}
	return nodebridge.TurnBashRequest{Op: "done", Completion: c}
}

func TestG28BgResumeDebounceAndDedupe(t *testing.T) {
	f := newBgFake()
	if !f.b.op(nodebridge.TurnBashRequest{Op: "shell-start", ID: "s1", ThreadID: "th"}) {
		t.Fatal("shell-start went to Node while it is idle")
	}
	if !f.b.op(bgDone("s1", nil)) || !f.b.op(bgDone("s2", nil)) || !f.b.op(bgDone("s1", map[string]any{"ok": false})) {
		t.Fatal("done went to Node")
	}
	if len(f.timers) != 1 {
		t.Fatalf("%d timers, want one debounce", len(f.timers))
	}
	if n := f.b.pendingResumes("th"); n != 3 {
		t.Fatalf("pendingResumes %d, want 2 + the timer", n)
	}
	f.fire(t, bgDebounce)
	if !reflect.DeepEqual(f.toNode, []string{"s1", "s2"}) {
		t.Fatalf("handed %v", f.toNode)
	}
	if n := f.b.pendingResumes("th"); n != 0 {
		t.Fatalf("pendingResumes %d after the flush", n)
	}
}

func TestG28BgResumeConsumed(t *testing.T) {
	f := newBgFake()
	f.b.op(bgDone("s1", nil))
	f.b.op(bgDone("s2", nil))
	f.b.op(nodebridge.TurnBashRequest{Op: "consumed", ID: "s1"})
	f.fire(t, bgDebounce)
	if !reflect.DeepEqual(f.toNode, []string{"s2"}) {
		t.Fatalf("handed %v", f.toNode)
	}
	// A completion landing after its read is suppressed for the TTL.
	f.b.op(nodebridge.TurnBashRequest{Op: "consumed", ID: "s3"})
	f.b.op(bgDone("s3", nil))
	if f.b.pendingResumes("th") != 0 {
		t.Fatal("a consumed id became pending")
	}
	f.now = f.now.Add(bgConsumedTTL + time.Second)
	f.b.op(bgDone("s3", nil))
	if f.b.pendingResumes("th") == 0 {
		t.Fatal("a consumed id past its TTL did not become pending")
	}
}

func TestG28BgResumeSuppressAndDeleted(t *testing.T) {
	f := newBgFake()
	f.b.op(bgDone("k", map[string]any{"ok": false, "fullyRead": true, "killed": true}))
	// A natural exit is news even fully read.
	f.b.op(bgDone("n", map[string]any{"fullyRead": true}))
	f.fire(t, bgDebounce)
	if !reflect.DeepEqual(f.toNode, []string{"n"}) {
		t.Fatalf("handed %v", f.toNode)
	}
	f.gone = true
	f.b.op(bgDone("x", nil))
	if f.b.pendingResumes("th") != 0 {
		t.Fatal("a deleted thread's completion became pending")
	}
}

func TestG28BgResumeBusyDefers(t *testing.T) {
	f := newBgFake()
	f.inGo = true
	f.busy = true
	f.b.op(bgDone("s1", nil))
	f.fire(t, bgDebounce)
	f.fire(t, bgDeferEvery)
	if len(f.resumed) != 0 || f.b.deferrals["th"] != 2 {
		t.Fatalf("resumed %v deferrals %d", f.resumed, f.b.deferrals["th"])
	}
	f.busy = false
	f.fire(t, bgDeferEvery)
	if !reflect.DeepEqual(f.resumed, [][]string{{"s1"}}) || len(f.toNode) != 0 {
		t.Fatalf("resumed %v toNode %v", f.resumed, f.toNode)
	}
}

func TestG28BgResumeRateLimit(t *testing.T) {
	f := newBgFake()
	f.inGo = true
	for i := 0; i < bgMaxPerMin; i++ {
		f.b.op(bgDone(string(rune('a'+i)), nil))
		f.fire(t, bgDebounce)
	}
	if len(f.resumed) != bgMaxPerMin {
		t.Fatalf("%d resumes", len(f.resumed))
	}
	f.b.op(bgDone("z", nil))
	f.fire(t, bgDebounce)
	tm := f.timers[len(f.timers)-1]
	// recent[0] was six debounces ago: 60s - 9s + 250ms.
	if want := time.Minute - time.Duration(bgMaxPerMin)*bgDebounce + 250*time.Millisecond; tm.d != want {
		t.Fatalf("rate-limit wait %v, want %v", tm.d, want)
	}
	f.fire(t, tm.d)
	if len(f.resumed) != bgMaxPerMin+1 {
		t.Fatalf("%d resumes after the wait", len(f.resumed))
	}
}

func TestG28BgResumeNodeUp(t *testing.T) {
	f := newBgFake()
	f.b.op(bgDone("s1", nil))
	// Node woke before the flush: the flush hands over.
	f.idle = false
	if f.b.op(bgDone("s2", nil)) || f.b.op(nodebridge.TurnBashRequest{Op: "shell-end", ID: "s2", ThreadID: "th"}) {
		t.Fatal("a notice stayed in Go with Node up")
	}
	f.fire(t, bgDebounce)
	if !reflect.DeepEqual(f.toNode, []string{"s1"}) {
		t.Fatalf("handed %v", f.toNode)
	}
	// consumed while Node is up: Go's copy goes, and Node gets it too.
	f.idle = true
	f.b.op(bgDone("s3", nil))
	f.idle = false
	if f.b.op(nodebridge.TurnBashRequest{Op: "consumed", ID: "s3"}) {
		t.Fatal("consumed stayed in Go with Node up")
	}
	f.b.handover()
	if !reflect.DeepEqual(f.toNode, []string{"s1"}) {
		t.Fatalf("handover handed %v", f.toNode)
	}
	f.idle = true
	f.b.op(bgDone("s4", nil))
	f.b.handover()
	if !reflect.DeepEqual(f.toNode, []string{"s1", "s4"}) || !f.timers[len(f.timers)-1].stopped {
		t.Fatalf("handover handed %v", f.toNode)
	}
}

func TestG28BgResumeTexts(t *testing.T) {
	items := []bgCompletion{
		{Kind: "shell", ID: "b1", Label: "make test", OK: true, Summary: "PASS"},
		{Kind: "agent", ID: "t2", Label: "review", OK: false},
	}
	lines := "  • [shell] \"make test\" (id: b1) ✅ succeeded; read full output with BashOutput — last output: PASS\n" +
		"  • [agent] \"review\" (id: t2) ❌ failed; read full output with TaskOutput"
	if got := bgCompletionLines(items); got != lines {
		t.Fatalf("lines:\n%s\nwant:\n%s", got, lines)
	}
	want := "<system-reminder>A background task you started has finished while you were idle:\n" + lines + "\n\n" +
		"Retrieve its full output (BashOutput for background shells, TaskOutput for background agents) and continue the original task to completion. " +
		"If everything the user asked for is now done, report the final result; otherwise keep working.</system-reminder>"
	if got := bgResumeText(items); got != want {
		t.Fatalf("resume text:\n%s", got)
	}
	if got := bgFoldText(items[:1]); got[:len("<system-reminder>Background task(s) started earlier")] != "<system-reminder>Background task(s) started earlier" {
		t.Fatalf("fold text: %s", got)
	}
	dur := 492000.0
	withDur := []bgCompletion{{Kind: "agent", ID: "t3", Label: "gradle build", OK: true, Summary: "BUILD OK", DurationMs: &dur}}
	wantDur := `  • [agent] "gradle build" (id: t3) ✅ succeeded (8m12s); read full output with TaskOutput — last output: BUILD OK`
	if got := bgCompletionLines(withDur); got != wantDur {
		t.Fatalf("duration line:\n%s\nwant:\n%s", got, wantDur)
	}
}

func TestG28BgResumeDrainForUserTurn(t *testing.T) {
	f := newBgFake()
	f.inGo = true
	f.b.op(bgDone("b1", nil))
	f.b.op(bgDone("b2", nil))
	items := f.b.peek("th")
	if len(items) != 2 || f.b.pendingResumes("th") != 3 {
		t.Fatalf("peek %d, pending %d", len(items), f.b.pendingResumes("th"))
	}
	// A third one lands while the user's turn is built: it stays pending.
	f.b.op(bgDone("b3", nil))
	f.b.drain("th", items)
	if got := f.b.peek("th"); len(got) != 1 || got[0].ID != "b3" {
		t.Fatalf("after drain: %+v", got)
	}
	// Drained ids are consumed: a late duplicate does not resume.
	f.b.op(bgDone("b1", nil))
	f.fire(t, bgDebounce)
	if !reflect.DeepEqual(f.resumed, [][]string{{"b3"}}) {
		t.Fatalf("resumed %v", f.resumed)
	}
	// All drained: the scheduled flush goes too.
	f.b.op(bgDone("b4", nil))
	f.b.drain("th", f.b.peek("th"))
	if f.b.pendingResumes("th") != 0 || !f.timers[len(f.timers)-1].stopped {
		t.Fatalf("pending %d", f.b.pendingResumes("th"))
	}
}

func TestG28BgResumeRequeue(t *testing.T) {
	f := newBgFake()
	f.b.op(bgDone("b1", nil))
	items := f.b.peek("th")
	f.b.mu.Lock()
	delete(f.b.pending, "th")
	delete(f.b.timers, "th")
	f.b.mu.Unlock()
	f.b.requeue("th", items)
	f.inGo = true
	f.fire(t, bgDeferEvery)
	if !reflect.DeepEqual(f.resumed, [][]string{{"b1"}}) {
		t.Fatalf("resumed %v", f.resumed)
	}
}
