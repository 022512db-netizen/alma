package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/capturehost"
	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/tasks"
	"github.com/yetone/alma/server-go/internal/threads"
)

// TestG245Parker: a Node unused for parkIdleAfter is parked, unless a
// request to it is open, a generation runs, a task Node runs is live or a
// launch would start Node; the power feed is not use.
func TestG245Parker(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv(loopsWokenKill, "")
	t.Setenv(schedWokenKill, "")
	t.Setenv("ALMA_NODE_PARK_REARM", "")
	bootNeed := ""
	prev := parkBootNeed
	parkBootNeed = func(*Server, context.Context) string { return bootNeed }
	t.Cleanup(func() { parkBootNeed = prev })

	db := routetest.DB(t, g49Schema)
	b := nodebridge.New(func() string { return "127.0.0.1:1" }, "x")
	b.Idle = func() bool { return true }
	gen := &genreg.Registry{}
	th := threads.New(func() string { return "" }, "", nil, nil, nil)
	th.EnableControls(&threads.Controls{Gen: gen})
	mirror := &tasks.Mirror{}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf}), db: db, Bridge: b, Threads: th,
		Registry: router.New(""), taskMirror: mirror, Capture: &capturehost.Service{}}
	s.early.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s.parkCtx.Store(&ctx)
	later := func() time.Time { return time.Now().Add(parkIdleAfter + time.Minute) }

	// Idle: nothing to park.
	if parked, _ := s.parkCheck(ctx, later()); parked {
		t.Fatal("parked an idle child")
	}

	// Woken for a plugin provider, then used a moment ago.
	s.need("bridge PluginProviders")
	if parked, _ := s.parkCheck(ctx, time.Now().Add(time.Minute)); parked {
		t.Fatal("parked a Node used a minute ago")
	}

	// A request forwarded to it is still open.
	r := httptest.NewRequest(http.MethodGet, "/api/threads/m1234567890abcdef", nil)
	done := s.parkTrack(r)
	if done == nil {
		t.Fatal("a forwarded request is not tracked")
	}
	if parked, hold := s.parkCheck(ctx, later()); parked || !strings.Contains(hold, "request") {
		t.Fatalf("open request: parked %v hold %q", parked, hold)
	}
	done()
	// Its end is use.
	if parked, _ := s.parkCheck(ctx, time.Now().Add(time.Minute)); parked {
		t.Fatal("parked right after an answer")
	}
	// A WebSocket upgrade and the power feed are not tracked.
	ws := httptest.NewRequest(http.MethodGet, "/ws/plugins", nil)
	ws.Header.Set("Upgrade", "websocket")
	if s.parkTrack(ws) != nil || s.parkTrack(httptest.NewRequest(http.MethodPost, "/api/native-power", nil)) != nil {
		t.Fatal("tracked an upgrade or the power feed")
	}

	// A generation running, then a claim.
	gen.NodeSet("t1")
	if parked, hold := s.parkCheck(ctx, later()); parked || !strings.Contains(hold, "generation") {
		t.Fatalf("generation: parked %v hold %q", parked, hold)
	}
	gen.NodeDelete("t1")

	// A task Node's agent runs.
	push := func(running bool) {
		body := `{"snapshot":true,"records":[{"id":"k1","text":"{\"id\":\"k1\"}","listText":"{\"id\":\"k1\"}","running":` + map[bool]string{true: "true", false: "false"}[running] + `}]}`
		w := httptest.NewRecorder()
		mirror.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tasks.MirrorPath, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("push: %d %s", w.Code, w.Body)
		}
	}
	push(true)
	if parked, hold := s.parkCheck(ctx, later()); parked || !strings.Contains(hold, "task") {
		t.Fatalf("task: parked %v hold %q", parked, hold)
	}
	// One of Go's own runs is not Node's.
	mirror.Own("k1", true)
	if ids := mirror.NodeRuns(); len(ids) != 0 {
		t.Fatalf("Go's run counted as Node's: %v", ids)
	}
	mirror.Own("k1", false)
	push(false)

	// What a launch would start Node for.
	bootNeed = "plugins enabled"
	if parked, hold := s.parkCheck(ctx, later()); parked || hold != "plugins enabled" {
		t.Fatalf("boot need: parked %v hold %q", parked, hold)
	}
	bootNeed = ""

	// A launch that left a startup step to Node: no Go route serves while
	// Node is parked, so it stays up (Discord: watsonldac).
	s.early.Store(false)
	s.earlyWhy = "step left: x"
	if parked, hold := s.parkCheck(ctx, later()); parked || hold != "startup steps left to Node (step left: x)" {
		t.Fatalf("early off: parked %v hold %q", parked, hold)
	}
	s.early.Store(true)

	// The power feed is not use: unused, so parked.
	s.parkUse("proxy POST /api/native-power")
	s.parkUse("proxy GET /api/health")
	parked, hold := s.parkCheck(ctx, later())
	if !parked || hold != "" {
		t.Fatalf("unused Node: parked %v hold %q", parked, hold)
	}
	if !s.Child.Idle() || s.Child.Parks() != 1 {
		t.Fatalf("after the park: idle %v parks %d", s.Child.Idle(), s.Child.Parks())
	}
	if s.park.last.Load() != 0 {
		t.Fatal("the clock was not reset")
	}

	// Woken again: the clock starts at the wake.
	s.need("proxy GET /api/threads/:id")
	if s.park.last.Load() == 0 {
		t.Fatal("the wake is not use")
	}
	if parked, _ := s.parkCheck(ctx, time.Now().Add(time.Minute)); parked {
		t.Fatal("parked right after a wake")
	}
	// The second park waits twice as long.
	if s.parkWindow() != 2*parkIdleAfter {
		t.Fatalf("window after one park: %s", s.parkWindow())
	}
	if parked, _ := s.parkCheck(ctx, later()); parked {
		t.Fatal("parked within the doubled window")
	}
	if parked, _ := s.parkCheck(ctx, time.Now().Add(2*parkIdleAfter+time.Minute)); !parked {
		t.Fatal("not parked after the doubled window")
	}
}

// TestG245ParkerClockStart: a Node woken with no use seen starts the clock
// at the first look.
func TestG245ParkerClockStart(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	s.Child.Demand("boot")
	now := time.Now()
	if parked, _ := s.parkCheck(context.Background(), now); parked {
		t.Fatal("parked at the first look")
	}
	if s.park.last.Load() != now.UnixNano() {
		t.Fatal("the clock did not start")
	}
}

func TestG245ParkPollNotUse(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LAZY_RUNSTATUS", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_BOARDS", "")
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	use := func(reason string) bool {
		t.Helper()
		s.park.last.Store(0)
		s.parkUse(reason)
		return s.park.last.Load() != 0
	}
	for _, c := range []struct {
		reason string
		use    bool
	}{
		{"proxy GET /api/threads/abc123/run-status", false},
		{"proxy GET /api/threads/abc123/run-status (deferred)", true}, // wake reason carries suffix
		{"proxy GET /api/threads/abc123", true},
		{"proxy GET /api/herdr/swarm", false},
		{"proxy GET /api/herdr/swarms", false},
		{"proxy GET /api/boards/by-pane/pane-1", false},
		{"proxy POST /api/herdr/swarm", true},
	} {
		if got := use(c.reason); got != c.use {
			t.Errorf("%q: use=%v, want %v", c.reason, got, c.use)
		}
	}

	t.Setenv("ALMA_NODE_GEN_LAZY_RUNSTATUS", "1")
	if !use("proxy GET /api/threads/abc123/run-status") {
		t.Error("RUNSTATUS kill switch should count run-status as use")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_BOARDS", "1")
	if !use("proxy GET /api/herdr/swarm") || !use("proxy GET /api/boards/by-pane/pane-1") {
		t.Error("BOARDS kill switch should count swarm/board polls as use")
	}
}

// TestG245ParkWindowCap: a Node woken now and then waits 5, 10, then at
// most 20 min before a park (Discord: royce: 200–495 MB held for an hour).
func TestG245ParkWindowCap(t *testing.T) {
	for parks, want := range []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 20 * time.Minute, 20 * time.Minute} {
		if got := parkWindowAfter(parks); got != want {
			t.Fatalf("after %d parks: %s, want %s", parks, got, want)
		}
	}
}

// TestG245ParkedReadyWakes: a Go route's wait on a parked Node (early
// serving off) wakes it instead of waiting 30 s for nothing and answering
// 503 until Alma quits (Discord: watsonldac).
func TestG245ParkedReadyWakes(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	// Never woken: a wait during the launch does not wake Node.
	_ = s.goReady(ctx)
	if !s.Child.Idle() {
		t.Fatal("a wait before any park woke Node")
	}
	s.need("boot: startup steps left to Node")
	if !s.Child.Park("test") || !s.Child.Idle() {
		t.Fatal("not parked")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	_ = s.goReady(ctx2)
	if s.Child.Idle() {
		t.Fatal("a Go route's wait left the parked Node asleep")
	}
}
