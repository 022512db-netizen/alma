package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A stopped turn settles its subagent run after generation_stopped is
// broadcast: the Crew panel refetches on that event and keeps reading while
// a run shows as active, so the row stops saying Running (Discord: tangcuyu).
func TestCVCrewStopSettles(t *testing.T) {
	var calls, settledAt atomic.Int32
	settledAt.Store(1 << 30)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/threads/t1/agent-crew" {
			http.NotFound(w, r)
			return
		}
		n := calls.Add(1)
		status, active, failed := "running", 1, 0
		if n >= settledAt.Load() {
			status, active, failed = "failed", 0, 1
		}
		fmt.Fprintf(w, `{"missions":[{"id":"m1","threadId":"t1","title":"Rebuild","objective":"Rebuild","status":%q,"createdAt":"2026-12-20T13:00:00Z","updatedAt":"2026-12-20T13:00:00Z","runs":[{"id":"r1","missionId":"m1","taskId":"k1","agentId":"coder","agentName":"coder","status":%q,"inputSummary":"x","createdAt":"2026-12-20T13:00:00Z","updatedAt":"2026-12-20T13:00:00Z"}],"handoffs":[],"summary":{"totalRuns":1,"completedRuns":0,"failedRuns":%d,"activeRuns":%d}}]}`, status, status, failed, active)
	}))
	defer srv.Close()
	old := cvCrewPoll
	cvCrewPoll = 50 * time.Millisecond
	defer func() { cvCrewPoll = old }()

	a := New()
	posted := make(chan func(), 64)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	a.current = "t1"
	a.crew.thread = "t1"
	pump := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	active := func() int {
		if d := a.crew.cache["t1"]; d != nil {
			return d.active
		}
		return -1
	}

	a.cvCrewFetch("t1")
	pump("the first read", func() bool { return active() == 1 })

	// The stop: the event refetches even before the run has settled, and
	// the poll picks the settle up.
	settledAt.Store(calls.Load() + 2)
	before := a.crew.seq["t1"]
	data, _ := json.Marshal(map[string]any{"threadId": "t1"})
	a.cvCrewOnEvent(api.Event{Type: "generation_stopped", Data: data})
	if a.crew.seq["t1"] == before {
		t.Fatal("generation_stopped did not refetch the crew")
	}
	pump("the settled run", func() bool { return active() == 0 })
	if got := a.crew.cache["t1"].missions[0].m.Runs[0].Status; got != "failed" {
		t.Fatalf("run status %q, want failed", got)
	}

	// Settled: no more reads.
	n := calls.Load()
	time.Sleep(4 * cvCrewPoll)
	for len(posted) > 0 {
		(<-posted)()
	}
	if a.crew.poll != nil || calls.Load() != n {
		t.Fatalf("still polling after the runs settled: %d -> %d reads", n, calls.Load())
	}
}
