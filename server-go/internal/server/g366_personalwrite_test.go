package server

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func g366Server(t *testing.T) (*Server, *[]string) {
	t.Helper()
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);
INSERT INTO chat_threads (id, title) VALUES ('main', 'm');`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	calls := &[]string{}
	g38Personal(s, calls)
	old := personalGOOS
	t.Cleanup(func() { personalGOOS = old })
	personalGOOS = "darwin"
	return s, calls
}

// TestG366PersonalWriteIdle: a personal write with no state.json attaches
// the empty agent in Go instead of waking Node; a setting it writes that
// needs Node wakes it then.
func TestG366PersonalWriteIdle(t *testing.T) {
	s, calls := g366Server(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.lazyRoute(ctx, personal.Group); err != nil {
		t.Fatal(err)
	}
	a := s.Personal.Current()
	if a == nil || !s.Personal.Pending() || !s.nodeIdle() || s.Child.WakeReason() != "" || len(*calls) != 0 {
		t.Fatalf("agent %v, idle %v, reason %q, calls %v", a != nil, s.nodeIdle(), s.Child.WakeReason(), *calls)
	}
	if _, err := os.Stat(personalStateFile()); !os.IsNotExist(err) {
		t.Fatalf("attach wrote state: %v", err)
	}
	// Again: the agent is there, nothing more happens.
	if err := s.lazyRoute(ctx, personal.Group); err != nil || s.Child.WakeReason() != "" {
		t.Fatalf("second: %v %q", err, s.Child.WakeReason())
	}

	set := func(js string) {
		v, _ := jsonx.Parse([]byte(js))
		patch, _ := jsonx.AsObject(v)
		a.UpdateSettings(patch)
	}
	set(`{"proactive":false}`)
	if err := a.SetMainThread(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if !s.nodeIdle() {
		t.Fatalf("a setting that needs no Node woke it (%q)", s.Child.WakeReason())
	}
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "1")
	set(`{"routing":{"notifications":true}}`)
	for end := time.Now().Add(3 * time.Second); s.nodeIdle() && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	if s.nodeIdle() || s.Child.WakeReason() != "personal notifications" {
		t.Fatalf("notifications: reason %q", s.Child.WakeReason())
	}
}

// TestG366KillSwitch: ALMA_NODE_GEN_LAZY_PERSONALWRITE=1 wakes Node as
// before.
func TestG366KillSwitch(t *testing.T) {
	s, _ := g366Server(t)
	t.Setenv("ALMA_NODE_GEN_LAZY_PERSONALWRITE", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_ = s.lazyRoute(ctx, personal.Group)
	if s.Child.WakeReason() != "route personal" || s.Personal.Current() != nil {
		t.Fatalf("reason %q", s.Child.WakeReason())
	}
}
