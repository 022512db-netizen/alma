package server

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The first to decide holds the loops: Go's idle launch, or Node's first
// start. B45 off or the kill switch: never Go's.
func TestG208Owner(t *testing.T) {
	t.Setenv(loopsWokenKill, "")
	s := &Server{Registry: router.New("")}
	if !s.loopsTake() || !s.loopsOwned() {
		t.Fatal("an idle launch did not take the loops")
	}
	for range 2 { // every Node start of the launch is told
		if got := s.loopGoNodeEnv(); !slices.Equal(got, []string{"ALMA_GO_LOOPS=1"}) {
			t.Fatalf("env: %v", got)
		}
	}
	n := &Server{Registry: router.New("")}
	if got := n.loopGoNodeEnv(); got != nil || n.loopsTake() || n.loopsOwned() {
		t.Fatalf("Node started first, yet Go took them: %v", got)
	}
	if off := (&Server{Registry: router.New("-" + "threads-http")}); off.loopsTake() {
		t.Fatal("taken with B45 off")
	}
	t.Setenv(loopsWokenKill, "1")
	if k := (&Server{Registry: router.New("")}); k.loopsTake() || k.loopGoNodeEnv() != nil {
		t.Fatal("taken with the kill switch on")
	}
}

// A timer Go holds never hands the loops over: a fire nobody took asks for
// Node and fires on a later tick, an unreadable loop is left alone, a tick
// without a database waits, and a watched thread stays until Node's write
// lands or the watch ends.
func TestG208OwnedTick(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	now := 1_800_000_000_000.0
	var turns, needs []string
	startFail := true
	d := loopDeps{
		db:   func() *sql.DB { return db },
		busy: func(string) bool { return false },
		startTurn: func(id string, frame []byte) (string, bool, bool) {
			if startFail {
				return "", false, false
			}
			turns = append(turns, id)
			return "c1", true, false
		},
		broadcast: func(context.Context, string, *jsonx.Object) {},
		need:      func(r string) { needs = append(needs, r) },
		now:       func() float64 { return now },
		owned:     true,
	}
	ctx := context.Background()
	const loop = `{"prompt":"check","intervalMs":600000,"startedAt":1799999400000,"iterations":2}`
	g50Loop(t, db, "t1", loop)
	tm := newLoopTimer([]string{"t1"})

	if loopTick(ctx, tm, d) || len(needs) != 1 || needs[0] != "thread loop" || tm.size() != 1 || len(turns) != 0 {
		t.Fatalf("not taken: %v %v %v", needs, tm.list(), turns)
	}
	if got, _ := g50Read(t, db, "t1"); got.String() != loop {
		t.Fatalf("not put back: %s", got)
	}
	startFail = false
	if loopTick(ctx, tm, d) || len(turns) != 1 || len(needs) != 1 {
		t.Fatalf("next tick: %v %v", turns, needs)
	}

	g50Loop(t, db, "t2", `{"prompt":"p","intervalMs":"1m","startedAt":1,"iterations":0}`)
	tm2 := newLoopTimer([]string{"t2"})
	if loopTick(ctx, tm2, d) || tm2.size() != 0 || len(needs) != 1 {
		t.Fatalf("unreadable: %v %v", tm2.list(), needs)
	}

	nodb := d
	nodb.db = func() *sql.DB { return nil }
	if loopTick(ctx, tm, nodb) || tm.size() != 1 {
		t.Fatal("no database: the timer ended")
	}

	w := newLoopTimer(nil)
	if !w.watch("gone", now+loopWatchMs) || loopTick(ctx, w, d) || w.size() != 1 {
		t.Fatalf("watched: %v", w.list())
	}
	now += loopWatchMs
	if loopTick(ctx, w, d) || w.size() != 0 || len(w.grace) != 0 {
		t.Fatalf("watch over: %v", w.list())
	}
	w.watch("t1", now+loopWatchMs) // Node's write landed: an active loop
	if loopTick(ctx, w, d) || w.size() != 1 || len(w.grace) != 0 {
		t.Fatalf("landed: %v %v", w.list(), w.grace)
	}
	w.stop()
	if w.watch("t1", now) {
		t.Fatal("watched after the timer ended")
	}
}

// GET /api/loops and a write Node answered reach Go's timer while it holds
// the loops.
func TestG208ListAndDeferred(t *testing.T) {
	t.Setenv(loopsWokenKill, "")
	db := routetest.DB(t, g49Schema)
	g50Loop(t, db, "t1", `{"prompt":"a","intervalMs":60000,"startedAt":10,"iterations":0}`)
	s := &Server{Registry: router.New(""), db: db}
	s.loopDeferred("t2")
	if s.loops != nil {
		t.Fatal("a timer appeared")
	}
	s.loopsTake()
	s.loops = newLoopTimer([]string{"t1"})
	w := httptest.NewRecorder()
	if err := s.loopsIdle(w, httptest.NewRequest("GET", "/api/loops", nil), nil, false); err != nil || w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"threadId":"t1"`) {
		t.Fatalf("list: %v %d %s", err, w.Code, w.Body)
	}
	s.loopDeferred("t2")
	if got := s.loops.list(); !slices.Equal(got, []string{"t1", "t2"}) {
		t.Fatalf("deferred: %v", got)
	}
}
