package threads

import (
	"context"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// nodeLessCtlRunner is ctlRunner whose turns are Node-less.
type nodeLessCtlRunner struct {
	ctlRunner
	stopped map[string]bool
}

func (r *nodeLessCtlRunner) NodeLess(turnID string) bool { return r.live[turnID] }

func (r *nodeLessCtlRunner) StopLocal(turnID string) bool {
	if !r.live[turnID] || r.stopped[turnID] {
		return false
	}
	r.stopped[turnID] = true
	r.log.add("stop-local " + turnID)
	return true
}

// TestLocalStopNodeLessTurn (G7 d step 6): with Node idle, a stop of a
// thread whose generation is a Node-less turn is served in Go alone — the
// turn's abort, the steering queue and the registry entry dropped,
// isGenerating false, thread_generating then generation_stopped, the stop
// gate opened — and Node is never asked for. A second stop finds the turn
// aborted: the idle reset.
func TestLocalStopNodeLessTurn(t *testing.T) {
	r := newLocalHubRig(t)
	runner := &nodeLessCtlRunner{ctlRunner: ctlRunner{log: r.log, live: map[string]bool{"tu1": true}}, stopped: map[string]bool{}}
	r.svc.ctl.Runner = runner
	gen := r.svc.ctl.Gen
	gen.NodeSet("th1")
	if !gen.GoOwn("th1", "tu1") {
		t.Fatal("GoOwn")
	}
	gen.SteerSet("th1", []string{"s1"})

	c := r.dial()
	if got := read(t, c); !strings.HasPrefix(got, `{"type":"generating_snapshot","data":{"ids":["th1"]`) {
		t.Fatal(got)
	}
	ctx := context.Background()
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th1"}}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`{"type":"thread_generating","data":{"id":"th1","isGenerating":false},"timestamp":"`,
		`{"type":"generation_stopped","data":{"threadId":"th1"},"timestamp":"`,
	} {
		if got := read(t, c); !strings.HasPrefix(got, want) {
			t.Fatalf("got %s\nwant %s…", got, want)
		}
	}
	if got := strings.Join(r.log.snapshot(), ","); got != "hold tu1,stop-local tu1,release tu1" {
		t.Fatalf("log %s", got)
	}
	if gen.Busy("th1") || len(gen.Steers("th1")) != 0 {
		t.Fatal("the registry entry and the steering queue are dropped")
	}
	var g int
	db := r.svc.ctl.DB()
	if err := db.QueryRow(`SELECT is_generating FROM chat_threads WHERE id = 'th1'`).Scan(&g); err != nil || g != 0 {
		t.Fatalf("is_generating %d (%v)", g, err)
	}
	if d := r.demanded.Load(); d != nil {
		t.Fatalf("Node asked for: %v", d)
	}

	// The turn still holds the thread but was aborted already: the reset.
	gen.NodeSet("th1")
	gen.GoOwn("th1", "tu1")
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th1"}}`)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, c); !strings.HasPrefix(got, `{"type":"thread_generating","data":{"id":"th1","isGenerating":false,"reason":"reset"}`) {
		t.Fatal(got)
	}
	if d := r.demanded.Load(); d != nil {
		t.Fatalf("Node asked for: %v", d)
	}
}

// TestEndGenerationNodeLess: a Node-less turn's end drops its registry
// entry with no frame to Node (none may run).
func TestEndGenerationNodeLess(t *testing.T) {
	r := newLocalHubRig(t)
	r.svc.ctl.Runner = &nodeLessCtlRunner{ctlRunner: ctlRunner{log: r.log, live: map[string]bool{"tu1": true}}, stopped: map[string]bool{}}
	gen := r.svc.ctl.Gen
	gen.NodeSet("th1")
	gen.GoOwn("th1", "tu1")
	if !r.svc.EndGeneration("th1", "tu1") || gen.Busy("th1") {
		t.Fatal("ended in Go with Node down")
	}
	if r.svc.EndGeneration("th1", "tu1") {
		t.Fatal("ended twice")
	}
}
