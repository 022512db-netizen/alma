package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG238ParkNode: parkNode parks only a woken lazy child, and then hands
// the personal agent back to Go (Pending again, Node idle). The terminal
// hook is TestG238Parked in package terminal (s.Terminal nil here).
func TestG238ParkNode(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf}), db: db, Registry: router.New("")}
	var calls []string // Node ops (stateChanged once Node holds the agent)
	g38Personal(s, &calls)
	ctx := context.Background()
	old := personalGOOS
	defer func() { personalGOOS = old }()
	personalGOOS = "linux"
	writePersonalState(t, `{"settings":{"threadId":"main","proactive":false}}`)
	s.personalAttachIdle(ctx)
	a := s.Personal.Current()
	if a == nil || !s.Personal.Pending() {
		t.Fatal("not attached")
	}
	if s.parkNode("never woken") {
		t.Fatal("parked a child never woken")
	}

	// The wake: Node's start op takes the agent.
	s.Child.Demand("test")
	o := jsonx.NewObject()
	o.Set("op", "start")
	o.Set("dir", userConfigDir("personal"))
	if _, err := s.Personal.Op(ctx, o); err != nil || s.Personal.Pending() {
		t.Fatalf("start: %v", err)
	}
	if !s.parkNode("idle") {
		t.Fatal("park refused")
	}
	if !s.nodeIdle() || !s.Personal.Pending() || s.Personal.Current() != a {
		t.Fatalf("after the park: idle %v pending %v", s.nodeIdle(), s.Personal.Pending())
	}
	if s.parkNode("again") {
		t.Fatal("parked twice")
	}
}
