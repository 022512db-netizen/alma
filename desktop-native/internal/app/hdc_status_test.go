package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcStatusEffectClearsOnIdleCapAndSessionSwitch(t *testing.T) {
	origGrace, origCap := hdcStatusIdleGrace, hdcStatusIdleStill
	origIdle, origLive, origWork := hdcStatusIdlePoll, hdcStatusLivePoll, hdcStatusWorkPoll
	hdcStatusIdleGrace = 25 * time.Millisecond
	hdcStatusIdleStill = 80 * time.Millisecond
	hdcStatusIdlePoll = 10 * time.Millisecond
	hdcStatusLivePoll = 15 * time.Millisecond
	hdcStatusWorkPoll = 15 * time.Millisecond
	t.Cleanup(func() {
		hdcStatusIdleGrace, hdcStatusIdleStill = origGrace, origCap
		hdcStatusIdlePoll, hdcStatusLivePoll, hdcStatusWorkPoll = origIdle, origLive, origWork
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"read": map[string]any{
					"text": "✻ Compacting conversation… (12s · esc to interrupt)\n❯ ",
				},
			},
		})
	}))
	defer srv.Close()

	var mu sync.Mutex
	a := &App{
		post: func(fn func()) {
			mu.Lock()
			defer mu.Unlock()
			fn()
		},
	}
	backend := herdr.NewChatBackend("local", srv.URL)
	ps := &hdcPaneSt{
		key:     "local:hc:p1",
		effects: map[string]*hdcEffect{},
	}
	t.Cleanup(func() {
		mu.Lock()
		ps.stopEffects()
		mu.Unlock()
	})

	sel := &hdcSel{
		HostID:  "local",
		Backend: backend,
		Pane: herdr.ChatPane{
			ID:          "hc:p1",
			SessionID:   "s1",
			Agent:       "claude",
			AgentStatus: "done",
		},
	}

	mu.Lock()
	a.hdcStatusEffect(sel, ps)
	mu.Unlock()

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			ok := cond()
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	// First observes the live spinner on the terminal even though pane is done.
	waitFor("live statusLine to be observed", func() bool {
		return ps.statusLine != nil && ps.statusLine.Live && !ps.elapsedFrom.IsZero()
	})

	// Once the idle cap elapses, statusLine and elapsedFrom must both clear instead of staying stuck.
	waitFor("statusLine and elapsedFrom to clear after idle cap", func() bool {
		return ps.statusLine == nil && ps.elapsedFrom.IsZero()
	})

	// Switching sessions while done also clears any stale statusLine/elapsedFrom immediately.
	mu.Lock()
	ps.statusLine = &herdr.StatusLine{Text: "Working…", Live: true, ElapsedMs: 5000}
	ps.elapsedFrom = time.Now().Add(-5 * time.Second)
	selNext := &hdcSel{
		HostID:  "local",
		Backend: backend,
		Pane: herdr.ChatPane{
			ID:          "hc:p1",
			SessionID:   "s2",
			Agent:       "claude",
			AgentStatus: "done",
		},
	}
	a.hdcStatusEffect(selNext, ps)
	clearedImmediately := ps.statusLine == nil && ps.elapsedFrom.IsZero()
	mu.Unlock()
	if !clearedImmediately {
		t.Fatal("expected session switch to immediately clear stale statusLine and elapsedFrom")
	}
}

// A compaction runs for minutes while herdr calls the pane done: the line,
// and with it Stop, stays as long as its counters move.
func TestHdcIdleWatchFollowsALongCompaction(t *testing.T) {
	start := time.Unix(1_000, 0)
	at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
	line := func(s int64) *herdr.StatusLine {
		return &herdr.StatusLine{Text: "Compacting conversation…", ElapsedMs: s * 1000, Live: true}
	}
	fresh := func() *hdcIdleWatch { return &hdcIdleWatch{liveAt: start, movedAt: start} }

	w := fresh()
	for s := int64(1); s <= 240; s++ {
		if !w.goesOn(line(s), at(float64(s))) {
			t.Fatalf("stopped reading after %d s of a compaction", s)
		}
	}
	if !w.goesOn(nil, at(242)) {
		t.Error("the next step's spinner gets a moment to show")
	}
	if !w.goesOn(line(1), at(242.4)) || !w.goesOn(nil, at(244)) {
		t.Error("the turn went on after the compaction and is followed")
	}
	if w.goesOn(nil, at(246)) {
		t.Error("read on with no spinner for more than a moment")
	}

	w = fresh()
	if !w.goesOn(nil, at(2)) || w.goesOn(nil, at(3)) {
		t.Error("a pane with no spinner is read for a moment only")
	}

	w = fresh()
	if !w.goesOn(line(12), at(1)) || !w.goesOn(line(12), at(60)) || w.goesOn(line(12), at(62)) {
		t.Error("a spinner that stands still for a minute is a dead screen")
	}
}
