package server

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func g273Server(t *testing.T) (*Server, *[]string) {
	t.Helper()
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	calls := &[]string{}
	g38Personal(s, calls)
	old := personalGOOS
	t.Cleanup(func() { personalGOOS = old })
	personalGOOS = "linux"
	writePersonalState(t, `{"settings":{"threadId":"main","proactive":false}}`)
	return s, calls
}

// TestG273PersonalRouteWaitsForBoot: a personal read that comes while the
// launch is still in lazyBoot waits for the boot's attach instead of
// waking Node.
func TestG273PersonalRouteWaitsForBoot(t *testing.T) {
	s, calls := g273Server(t)
	ctx := context.Background()
	s.bootPending.Store(true)
	done := make(chan error, 1)
	go func() { done <- s.lazyRoute(ctx, personal.Group) }()
	time.Sleep(150 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("answered before the boot ended: %v", err)
	default:
	}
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

// TestG273BootLeftItToNode: a boot that did not attach the agent (here,
// none ran) still has the route ask for Node, after the wait.
func TestG273BootLeftItToNode(t *testing.T) {
	s, _ := g273Server(t)
	s.bootPending.Store(true)
	go func() {
		time.Sleep(100 * time.Millisecond)
		s.bootPending.Store(false)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	if err := s.lazyRoute(ctx, personal.Group); err == nil {
		t.Fatal("served without the agent")
	}
	if s.Child.WakeReason() != "route personal" {
		t.Fatalf("reason %q", s.Child.WakeReason())
	}
}

// TestG273BootWaitKillSwitch: ALMA_NODE_GEN_LAZY_BOOTWAIT=1 wakes Node at
// once, as before.
func TestG273BootWaitKillSwitch(t *testing.T) {
	s, _ := g273Server(t)
	t.Setenv("ALMA_NODE_GEN_LAZY_BOOTWAIT", "1")
	s.bootPending.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_ = s.lazyRoute(ctx, personal.Group)
	if s.Child.WakeReason() != "route personal" || time.Since(start) > 2*time.Second {
		t.Fatalf("reason %q after %s", s.Child.WakeReason(), time.Since(start))
	}
}
