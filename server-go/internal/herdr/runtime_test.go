package herdr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// runtimeTimers is setTimeout and setInterval kept for the test to fire.
type runtimeTimers struct {
	mu      sync.Mutex
	pending []runtimeTimer
	every   []float64
	stopped int
}

type runtimeTimer struct {
	ms float64
	f  func()
}

func (r *runtimeTimers) after(ms float64, f func()) func() {
	r.mu.Lock()
	r.pending = append(r.pending, runtimeTimer{ms, f})
	r.mu.Unlock()
	return func() {}
}

func (r *runtimeTimers) everyMs(ms float64, f func()) func() {
	r.mu.Lock()
	r.every = append(r.every, ms)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.stopped++
		r.mu.Unlock()
	}
}

// fire runs the pending timers of ms, and gives back how many there were.
func (r *runtimeTimers) fire(ms float64) int {
	r.mu.Lock()
	var run []func()
	keep := r.pending[:0]
	for _, t := range r.pending {
		if t.ms == ms {
			run = append(run, t.f)
		} else {
			keep = append(keep, t)
		}
	}
	r.pending = keep
	r.mu.Unlock()
	for _, f := range run {
		f()
	}
	return len(run)
}

func TestRuntimeFollowsTasks(t *testing.T) {
	dir := t.TempDir()
	clock := newFakeClock()
	now := 1_800_000_000_000.0
	timers := &runtimeTimers{}
	var mu sync.Mutex
	var stops []TaskStop
	followed := 0
	old := snapsClient(paneSnap(t, "working", "claude"), paneSnap(t, "working", "claude"), paneSnap(t, "blocked", "claude"))
	r := NewRuntime(RuntimeOptions{
		DataDir: dir,
		Old:     old,
		NoCore:  true,
		Hub:     HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: "/home/u", Clock: clock},
		OnTaskStopped: func(s TaskStop) {
			mu.Lock()
			stops = append(stops, s)
			mu.Unlock()
		},
		OnFollowedChange: func() {
			mu.Lock()
			followed++
			mu.Unlock()
		},
		Now:    func() float64 { return now },
		After:  timers.after,
		Every:  timers.everyMs,
		Getenv: func(string) string { return "" },
		Home:   "/home/u",
	})
	r.Watches.Watch(obj("paneId", "w1:p1", "threadId", "th", "task", "fix it", "workspace", "w", "workspaceId", "w1", "agent", "claude"))
	r.Start()
	r.Start() // a second Start does nothing
	for range 3 {
		clock.Advance(2 * time.Second)
	}
	r.Listener.Wait()

	if got := r.Use.LastUsed("w1:p1"); got != now {
		t.Fatalf("the status change did not mark the pane used: %v", got)
	}
	r.PhoneAlerts.mu.Lock()
	_, seen := r.PhoneAlerts.born["w1:p1"]
	r.PhoneAlerts.mu.Unlock()
	if !seen {
		t.Fatal("the phone alert gate never saw the pane")
	}
	if p := r.PaneSession("w1:p1"); p == nil || p.Val("agent_status") != "blocked" {
		t.Fatalf("paneSession %v", p)
	}
	if r.PaneSession("w1:p9") != nil {
		t.Fatal("a pane the snapshot doesn't have")
	}
	// The pane extras: used just now, the pane says when, to the minute.
	r.Hub.Redecorate()
	clock.Advance(time.Second)
	if p := r.PaneSession("w1:p1"); p == nil || p.Val("last_active") != float64(int64(now)/60_000*60_000) {
		t.Fatalf("pane extras: %s", jsonx.MarshalString(p))
	}
	// The followed chat stopped: once it settles the agent hears, and the
	// running-tasks list is told, a second after.
	if n := timers.fire(SettleMS); n != 1 {
		t.Fatalf("%d stop timers", n)
	}
	if n := timers.fire(1_000); n != 1 {
		t.Fatalf("%d followed-change timers", n)
	}
	mu.Lock()
	if len(stops) != 1 || stops[0].Status != "blocked" || followed != 1 {
		mu.Unlock()
		t.Fatalf("stops %+v, followed changes %d", stops, followed)
	}
	mu.Unlock()
	if !strings.Contains(jsonx.MarshalString(stops[0].Watch), `"paneId":"w1:p1"`) {
		t.Fatalf("the stop's watch %s", jsonx.MarshalString(stops[0].Watch))
	}
	list, err := r.Followed()
	if err != nil || len(list) != 1 {
		t.Fatalf("followed %v %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "task-watches.json")); err != nil {
		t.Fatalf("the watches were not kept: %v", err)
	}

	timers.mu.Lock()
	every := append([]float64(nil), timers.every...)
	timers.mu.Unlock()
	if len(every) != 1 || every[0] != 5*60_000 {
		t.Fatalf("idle checks every %v", every)
	}
	r.Stop()
	r.Stop()
	if timers.stopped != 1 {
		t.Fatalf("the idle check stopped %d times", timers.stopped)
	}
	n := old.snapshotCalls()
	clock.Advance(10 * time.Second)
	if old.snapshotCalls() != n {
		t.Fatal("the hub still reads after Stop")
	}
}

func TestRuntimePhoneSeen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "herdr")
	o := RuntimeOptions{DataDir: dir, Old: snapsClient(nil), NoCore: true, Getenv: func(string) string { return "" }, Home: "/home/u"}
	r := NewRuntime(o)
	if r.phoneSeen.Load() {
		t.Fatal("seen before the phone came")
	}
	r.MarkPhoneSeen()
	r.MarkPhoneSeen()
	raw, err := os.ReadFile(filepath.Join(dir, "phone-seen"))
	if err != nil || !strings.HasSuffix(string(raw), "Z") {
		t.Fatalf("phone-seen %q %v", raw, err)
	}
	if !NewRuntime(o).phoneSeen.Load() {
		t.Fatal("the next run forgot the phone")
	}
}

func TestRuntimeBackends(t *testing.T) {
	env := func(string) string { return "" }
	// A named session: that session's herdr, no herdr-core, no followed tasks.
	r := NewRuntime(RuntimeOptions{DataDir: t.TempDir(), Session: "s1", Getenv: env, Home: "/home/u"})
	if r.hasCore || r.Hub.core != nil {
		t.Fatal("a named session has no herdr-core")
	}
	if got, want := r.Hub.old.Socket(), herdrSocketPath("s1", env, "/home/u", runtime.GOOS); got != want {
		t.Fatalf("socket %q, want %q", got, want)
	}
	if r.Watches.file != "" {
		t.Fatal("watches kept with no one to tell")
	}
	if r.Sleep.file != "" || r.CoreIds != nil || r.CoreSource != nil || r.Router.Core != nil {
		t.Fatal("a named session keeps no sleeping chats and has no herdr-core")
	}
	// Alma's own herdr and herdr-core.
	r = NewRuntime(RuntimeOptions{DataDir: t.TempDir(), Getenv: env, Home: "/home/u"})
	cb, ok := r.Hub.core.(CoreBackend)
	if !ok || !r.hasCore {
		t.Fatalf("core %T", r.Hub.core)
	}
	if got, want := cb.Socket(), coreSocketCandidates(env, "/home/u", runtime.GOOS)[0]; got != want {
		t.Fatalf("core socket %q, want %q", got, want)
	}
	if got, want := r.Hub.old.Socket(), herdrSocketCandidates(env, "/home/u", runtime.GOOS)[0]; got != want {
		t.Fatalf("socket %q, want %q", got, want)
	}
	if r.CoreSource != cb.Source || r.CoreIds == nil || r.Router.Core != RouteCore(cb.Source) {
		t.Fatal("herdr-core is not the router's")
	}
	if got, want := r.Sleep.file, filepath.Join(HerdrSharedDir("/home/u"), "sleeping.json"); got != want {
		t.Fatalf("sleeping chats in %q, want %q", got, want)
	}
	// A pane on another computer is remote only with herdr-core.
	far := CorePrefix + "far.example:t1"
	if got, want := r.Status.o.Remote(far), CoreRemoteAddress(true, far) != ""; got != want {
		t.Fatalf("remote %v, want %v", got, want)
	}
	if r.Status.o.Remote("w1:p1") {
		t.Fatal("an old herdr pane is remote")
	}
	// ALMA_HERDR_SHARED_DIR moves the sleeping chats.
	shared := t.TempDir()
	r = NewRuntime(RuntimeOptions{DataDir: t.TempDir(), NoCore: true, Getenv: func(k string) string {
		if k == "ALMA_HERDR_SHARED_DIR" {
			return shared
		}
		return ""
	}, Home: "/home/u"})
	if r.Sleep.file != filepath.Join(shared, "sleeping.json") {
		t.Fatalf("sleeping chats in %q", r.Sleep.file)
	}
}

func TestRuntimeMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"this.hub = new HerdrHub(this.client, this.core);",
		"mirrorDir: path.join(options.dataDir, 'machines'),",
		"this.watches = new HerdrTaskWatches(options.onTaskStopped ? path.join(options.dataDir, 'task-watches.json') : null, Date.now, () =>",
		"if (options.onTaskStopped) setInterval(() => void this.checkIdle(), 5 * 60_000).unref();",
		"this.phoneSeenFile = path.join(options.dataDir, 'phone-seen');",
		"this.activity = new HerdrLiveActivity(path.join(options.dataDir, 'live-activity.json'), push => options.onLiveActivity?.(push));",
		"this.hub.start();",
		"this.sharedDir = session ? null : (process.env.ALMA_HERDR_SHARED_DIR || herdrSharedDir());",
		"this.sleep = new HerdrSleep(this.sharedDir ? path.join(this.sharedDir, 'sleeping.json') : null, this.sharedDir ? [path.join(options.dataDir, 'sleeping.json')] : []);",
		"this.coreIds = core ? new HerdrCoreIds((method, params, ms) => core.client.call(method, params, ms), () => this.hub.redecorate()) : null;",
		"this.hub.setPaneExtras((id, rawPane) => {",
		"this.hub.setWorkspaceExtras((id, panes) => {",
		"execFile('lsof', ['-nP', '-Fpn', '-p', pids.join(',')], { maxBuffer: 16 * 1024 * 1024, timeout: 5_000 }",
		"return followedChats(this.watches.all(), this.hub.currentSnapshot(), this.hub.isOnline());",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("index.ts no longer has %q", want)
		}
	}
}
