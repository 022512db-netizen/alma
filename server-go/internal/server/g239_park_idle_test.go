package server

import (
	"context"
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/threads"
)

// TestG239ParkIdle: a park takes back the sends and loops a Node that
// started first held (Go's timers run, a later Node is told), and starts
// the background-resume handover again; the kill switch leaves them Node's.
func TestG239ParkIdle(t *testing.T) {
	for _, kill := range []bool{false, true} {
		t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
		t.Setenv(loopsWokenKill, "")
		t.Setenv(schedWokenKill, "")
		t.Setenv("ALMA_NODE_PARK_REARM", "")
		db := routetest.DB(t, g49Schema)
		b := nodebridge.New(func() string { return "127.0.0.1:1" }, "x")
		b.Idle = func() bool { return true }
		th := threads.New(func() string { return "" }, "", nil, nil, nil)
		th.EnableControls(&threads.Controls{Gen: &genreg.Registry{}})
		s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf}), db: db, Bridge: b, Threads: th, Registry: router.New("")}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		s.parkCtx.Store(&ctx)

		// Node started first: it holds them.
		s.Child.Demand("boot")
		if s.loopGoNodeEnv() != nil || s.schedGoNodeEnv() != nil {
			t.Fatal("Go held them before Node")
		}
		if kill {
			t.Setenv("ALMA_NODE_PARK_REARM", "1")
		}
		if !s.parkNode("idle") {
			t.Fatal("park refused")
		}
		if kill {
			if s.loopsOwned() || s.schedOwned() || s.liveLoops() != nil {
				t.Fatal("kill switch: taken back")
			}
			continue
		}
		if !s.loopsOwned() || !s.schedOwned() || s.liveLoops() == nil {
			t.Fatalf("after the park: loops %v sends %v", s.loopsOwned(), s.schedOwned())
		}
		s.schedMu.Lock()
		timer := s.sched
		s.schedMu.Unlock()
		if timer == nil {
			t.Fatal("no send timer")
		}
		if got := append(s.loopGoNodeEnv(), s.schedGoNodeEnv()...); !slices.Equal(got, []string{"ALMA_GO_LOOPS=1", "ALMA_GO_SCHEDSENDS=1"}) {
			t.Fatalf("the next Node is told %v", got)
		}
		// Owned: the next wake does not stop them.
		s.Child.Demand("again")
		if !s.loopsOwned() || !s.schedOwned() {
			t.Fatal("handed back at the wake")
		}
	}
}
