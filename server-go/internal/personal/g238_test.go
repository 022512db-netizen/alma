package personal

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG238Parked: after a park the agent is Go's alone again (Pending, as
// after AttachIdle), whether Go attached it or Node's start built it; the
// next wake's start finds the same agent. No agent, or the kill switch:
// nothing changes.
func TestG238Parked(t *testing.T) {
	ctx := context.Background()
	svc, _, _, dir, _ := g38Setup(t, `{"settings":{"threadId":"main"}}`)
	svc.Parked()
	if svc.Pending() || svc.Current() != nil {
		t.Fatal("parked with no agent")
	}

	// Node's start built the agent (no Go attach).
	if _, err := svc.Op(ctx, obj("op", "start", "dir", dir)); err != nil {
		t.Fatal(err)
	}
	a := svc.Current()
	if a == nil || svc.Pending() || !svc.NodeStarted() {
		t.Fatal("start")
	}
	svc.Parked()
	if !svc.Pending() || svc.NodeStarted() || svc.Current() != a {
		t.Fatal("not Go's again after the park")
	}
	// The next wake: Node's start finds this agent.
	v, err := svc.Op(ctx, obj("op", "start", "dir", dir))
	snap, _ := jsonx.AsObject(v)
	if err != nil || snap == nil || svc.Current() != a || svc.Pending() || !svc.NodeStarted() {
		t.Fatalf("second start: %v %v", v, err)
	}

	// The kill switch keeps the agent Node's.
	t.Setenv("ALMA_NODE_PARK_REARM", "1")
	svc.Parked()
	if svc.Pending() || !svc.NodeStarted() {
		t.Fatal("rearmed with the kill switch")
	}
}
