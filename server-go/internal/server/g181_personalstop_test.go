package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/threads"
)

// G181: NodeHost.StopGeneration takes Go's stop, else asks Node; the
// personal kill switch leaves the hook unset.
func TestG181NodeHostStop(t *testing.T) {
	var asked int
	h := &personal.NodeHost{Call: func(context.Context, any, bool) (any, error) {
		asked++
		return nil, nil
	}}
	served := true
	h.GoStopGeneration = func(string) bool { return served }
	ctx := context.Background()
	h.StopGeneration(ctx, "t")
	if asked != 0 {
		t.Fatalf("Go stop: Node asked %d", asked)
	}
	served = false
	h.StopGeneration(ctx, "t")
	if asked != 1 {
		t.Fatalf("Node stop: Node asked %d", asked)
	}

	s := &Server{Threads: &threads.Service{}}
	h2 := &personal.NodeHost{}
	s.personalStartTurnGo(h2)
	if h2.GoStopGeneration == nil {
		t.Error("hook not set")
	}
	t.Setenv(personalStartNodeKey, "1")
	h3 := &personal.NodeHost{}
	s.personalStartTurnGo(h3)
	if h3.GoStopGeneration != nil {
		t.Error("kill switch: hook set")
	}
}
