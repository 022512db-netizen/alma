package threads

import (
	"context"
	"testing"
	"time"
)

// TestLocalHubTurnEndFanout (G7d step 3): a turn Go's hub announces while
// Node is idle gets applyThreadSyncSideEffects' turn-end fan-out, behind
// Node's gate: isGenerating === false, not a reset (postmortem 012), once
// per turn, re-opened by isGenerating === true.
func TestLocalHubTurnEndFanout(t *testing.T) {
	r := newLocalHubRig(t)
	ended := make(chan string, 16)
	r.svc.OnTurnEnd = func(id string) { ended <- id }
	ctx := context.Background()
	gen := func(id string, on any, reason string) {
		d := map[string]any{"id": id, "isGenerating": on}
		if reason != "" {
			d["reason"] = reason
		}
		if err := r.svc.Broadcast(ctx, "thread_generating", d, nil); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step, id string) {
		t.Helper()
		select {
		case got := <-ended:
			if got != id {
				t.Fatalf("%s: fan-out for %q, want %q", step, got, id)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: no fan-out, want %q", step, id)
		}
	}
	none := func(step string) {
		t.Helper()
		select {
		case got := <-ended:
			t.Fatalf("%s: fan-out for %q, want none", step, got)
		case <-time.After(100 * time.Millisecond):
		}
	}

	gen("t1", true, "")
	none("a turn starting")
	gen("t1", false, "")
	want("the turn ending", "t1")
	gen("t1", false, "")
	none("the same end announced again")
	gen("t1", true, "")
	gen("t1", false, "reset")
	none("a reset")
	gen("t1", false, "")
	want("the turn ending after a reset", "t1")
	gen("t2", false, "")
	want("another thread", "t2")
	gen("", false, "")
	gen("t3", "false", "")
	gen("t3", 0, "")
	none("no id, a non-boolean isGenerating")
	if err := r.svc.Broadcast(ctx, "generation_completed", map[string]any{"threadId": "t4"}, nil); err != nil {
		t.Fatal(err)
	}
	none("another broadcast type")
	if d := r.demanded.Load(); d != nil {
		t.Fatalf("the fan-out asked for Node: %v", d)
	}
}
