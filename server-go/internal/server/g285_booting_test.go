package server

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/personal"
)

// TestG285BootingBeforeRun: main marks the boot pending before the
// listener serves, so a personal read that comes before Run started waits
// for the boot's attach instead of waking Node (the desktop app's first
// requests raced Run's first line: "wake route personal" at launch).
func TestG285BootingBeforeRun(t *testing.T) {
	s, calls := g273Server(t)
	ctx := context.Background()
	s.Booting()
	done := make(chan error, 1)
	go func() { done <- s.lazyRoute(ctx, personal.Group) }()
	time.Sleep(150 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("answered before the boot ended: %v", err)
	default:
	}
	// Run: the boot attaches the agent, then clears the mark.
	s.bootPending.Store(true)
	s.personalAttachIdle(ctx)
	s.bootPending.Store(false)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
	if !s.nodeIdle() || s.Child.WakeReason() != "" || len(*calls) != 0 {
		t.Fatalf("Node: idle %v, reason %q, calls %v", s.nodeIdle(), s.Child.WakeReason(), *calls)
	}
}
