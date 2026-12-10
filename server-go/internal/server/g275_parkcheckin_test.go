package server

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/cron"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG275ParkerCheckIn: with a proactive check-in on, a woken Node held
// itself up for good ("Node kept up: personal check-in"): the parker asks
// the boot's question while Node is awake, and the cron CRUD gate said
// "Node is not idle". Asked by the parker, the gate is the one of the
// Node it would park; a boot with Node awake still names the need.
func TestG275ParkerCheckIn(t *testing.T) {
	s, calls := g273Server(t)
	writePersonalState(t, `{"settings":{"threadId":"main","proactive":true}}`)
	if _, err := s.db.Exec(`INSERT INTO chat_threads (id, title) VALUES ('main', 'Alma')`); err != nil {
		t.Fatal(err)
	}
	s.Personal.Node.CronStep = func(*jsonx.Object) (any, error) { return nil, nil }
	c := &cron.Service{Now: time.Now, WSURL: func() string { return "ws://example.invalid/ws/threads" },
		GoOps: func(string, *jsonx.Object) (*jsonx.Object, bool, error) { return nil, false, nil }}
	t.Cleanup(c.Stop)
	c.SelfStart(t.TempDir(), "UTC")
	s.Cron = c

	ctx := context.Background()
	parker := context.WithValue(ctx, parkQuiet{}, true)
	if r := s.personalBootNeed(parker, s.db); r != "" {
		t.Fatalf("idle, parker: %q", r)
	}
	s.need("test wake")
	if s.nodeIdle() {
		t.Fatal("not woken")
	}
	if r := s.personalBootNeed(parker, s.db); r != "" {
		t.Fatalf("awake, parker: %q", r)
	}
	if r := s.personalBootNeed(ctx, s.db); r != "personal check-in" {
		t.Fatalf("awake, not the parker: %q", r)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_CRONCRUD", "1")
	if r := s.personalBootNeed(parker, s.db); r != "personal check-in" {
		t.Fatalf("kill switch: %q", r)
	}
	if len(*calls) != 0 {
		t.Fatalf("Node ops %v", *calls)
	}
}
