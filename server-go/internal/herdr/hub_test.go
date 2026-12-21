package herdr

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeClock runs its timers in the test's goroutine, in time order, when
// it is advanced (vi.useFakeTimers and advanceTimersByTimeAsync).
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	seq    int
	timers []*fakeTimer
}

type fakeTimer struct {
	c    *fakeClock
	at   time.Time
	seq  int
	f    func()
	done bool
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.UnixMilli(1_800_000_000_000)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	t := &fakeTimer{c: c, at: c.now.Add(d), seq: c.seq, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

// Advance runs every timer due within d (and those they set), then moves
// the clock to the end.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	end := c.now.Add(d)
	for {
		var next *fakeTimer
		live := c.timers[:0]
		for _, t := range c.timers {
			if t.done {
				continue
			}
			live = append(live, t)
			if !t.at.After(end) && (next == nil || t.at.Before(next.at) || (t.at.Equal(next.at) && t.seq < next.seq)) {
				next = t
			}
		}
		c.timers = live
		if next == nil {
			break
		}
		next.done = true
		if next.at.After(c.now) {
			c.now = next.at
		}
		c.mu.Unlock()
		next.f()
		c.mu.Lock()
	}
	if end.After(c.now) {
		c.now = end
	}
	c.mu.Unlock()
}

// fakeBackend is hub.test.ts' fake client: a socket that is there, a
// snapshot function and a subscribe that only remembers its listener.
type fakeBackend struct {
	mu          sync.Mutex
	socket      string
	sockets     []string
	snap        func(b *fakeBackend) (*jsonx.Object, error)
	calls       int
	subscribes  int
	emit        func(string, *jsonx.Object)
	onSubscribe func(onClose func(error))
}

func (b *fakeBackend) Socket() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.socket
}

func (b *fakeBackend) SetSocket(s string) {
	b.mu.Lock()
	b.socket = s
	b.mu.Unlock()
}

func (b *fakeBackend) Sockets() []string { return b.sockets }

func (b *fakeBackend) Snapshot(context.Context) (*jsonx.Object, error) {
	b.mu.Lock()
	b.calls++
	f := b.snap
	b.mu.Unlock()
	if f == nil {
		return nil, errors.New("no snapshot")
	}
	return f(b)
}

func (b *fakeBackend) Subscribe(onEvent func(string, *jsonx.Object), onClose func(error)) func() {
	b.mu.Lock()
	b.subscribes++
	b.emit = onEvent
	hook := b.onSubscribe
	b.mu.Unlock()
	if hook != nil {
		hook(onClose)
	}
	return func() {}
}

func (b *fakeBackend) snapshotCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

const hereSock = "/run/herdr.sock"

func jobj(t *testing.T, js string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		t.Fatalf("not an object: %s", js)
	}
	return o
}

// paneSnap is hub.test.ts pane(status, agent).
func paneSnap(t *testing.T, status string, agent any) *jsonx.Object {
	a := `"claude"`
	if agent == nil {
		a = "null"
	} else if s, ok := agent.(string); ok {
		a = `"` + s + `"`
	}
	return jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":`+a+`,"agent_status":"`+status+`","terminal_title_stripped":"Fix the bug"}]}`)
}

// snapsClient is fakeClient(snapshots): each read the next one, the last
// again after; a nil one fails.
func snapsClient(snaps ...*jsonx.Object) *fakeBackend {
	return &fakeBackend{socket: hereSock, sockets: []string{hereSock}, snap: func(b *fakeBackend) (*jsonx.Object, error) {
		i := min(b.calls-1, len(snaps)-1)
		if snaps[i] == nil {
			return nil, errors.New("herdr is down")
		}
		return snaps[i], nil
	}}
}

type hubRig struct {
	t     *testing.T
	clock *fakeClock
	hub   *HerdrHub
	mu    sync.Mutex
	got   []*jsonx.Object
}

func newHubRig(t *testing.T, old, core Backend, present ...string) *hubRig {
	r := &hubRig{t: t, clock: newFakeClock()}
	there := map[string]bool{hereSock: true, "/run/live.sock": true}
	for _, p := range present {
		there[p] = true
	}
	r.hub = NewHerdrHub(old, core, HerdrHubOptions{Present: func(s string) bool { return there[s] }, Home: "/home/u", Clock: r.clock})
	return r
}

func (r *hubRig) join() {
	r.hub.Join(func(m *jsonx.Object) {
		r.mu.Lock()
		r.got = append(r.got, m)
		r.mu.Unlock()
	})
}

func (r *hubRig) of(typ string) []*jsonx.Object {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*jsonx.Object
	for _, m := range r.got {
		if m.Val("type") == typ {
			out = append(out, m)
		}
	}
	return out
}

func firstPanes(msgs []*jsonx.Object) []*jsonx.Object {
	var out []*jsonx.Object
	for _, m := range msgs {
		panes, _ := objOf(m.Val("snapshot")).Val("panes").([]any)
		out = append(out, objOf(panes[0]))
	}
	return out
}

func paneIDs(snap *jsonx.Object) []string {
	panes, _ := snap.Val("panes").([]any)
	var out []string
	for _, p := range panes {
		s, _ := objOf(p).Val("pane_id").(string)
		out = append(out, s)
	}
	return out
}

func TestHubKickMidRefresh(t *testing.T) {
	var r *hubRig
	b := &fakeBackend{socket: hereSock, sockets: []string{hereSock}}
	b.snap = func(b *fakeBackend) (*jsonx.Object, error) {
		if b.calls == 1 {
			// The kick for a new tab lands while the first read is out.
			r.hub.Kick()
			r.clock.Advance(100 * time.Millisecond)
			return paneSnap(t, "idle", "claude"), nil
		}
		return jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle"},{"pane_id":"w1:p9","tab_id":"w1:t9","workspace_id":"w1","agent":null,"agent_status":"unknown"}]}`), nil
	}
	r = newHubRig(t, b, nil)
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	r.clock.Advance(100 * time.Millisecond)
	r.hub.Stop()
	snaps := r.of("snapshot")
	last := objOf(snaps[len(snaps)-1].Val("snapshot"))
	if ids := paneIDs(last); !strings.Contains(strings.Join(ids, ","), "w1:p9") {
		t.Fatalf("the kick mid-read was lost: %v", ids)
	}
}

func TestHubStatusChanges(t *testing.T) {
	r := newHubRig(t, snapsClient(paneSnap(t, "working", "claude"), paneSnap(t, "working", "claude"), paneSnap(t, "blocked", "claude"), paneSnap(t, "blocked", nil)), nil)
	r.join()
	r.hub.Start()
	for range 4 {
		r.clock.Advance(2 * time.Second)
	}
	r.hub.Stop()
	if got := jsonx.MarshalString(r.got[0]); got != `{"type":"herdr","online":true}` {
		t.Fatalf("first message %s", got)
	}
	changes := r.of("status")
	if len(changes) != 1 {
		t.Fatalf("changes %d", len(changes))
	}
	c := objOf(changes[0].Val("change"))
	if c.Val("pane_id") != "w1:p1" || c.Val("from") != "working" || c.Val("to") != "blocked" || c.Val("title") != "Fix the bug" {
		t.Fatalf("change %s", jsonx.MarshalString(c))
	}
	if n := len(r.of("snapshot")); n != 3 {
		t.Fatalf("snapshots %d", n)
	}
}

func TestHubSetupWhileOffline(t *testing.T) {
	r := newHubRig(t, snapsClient(nil, paneSnap(t, "idle", "claude")), nil)
	phase := "stopped"
	r.hub.SetSetup(func() *jsonx.Object { return jobj(t, `{"phase":"`+phase+`"}`) })
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	phase = "starting"
	r.hub.Announce()
	if !r.hub.Check() {
		t.Fatal("check: offline")
	}
	r.hub.Stop()
	herdr := r.of("herdr")
	if herdr[0].Val("online") != false || objOf(herdr[0].Val("setup")).Val("phase") != "stopped" {
		t.Fatalf("first %s", jsonx.MarshalString(herdr[0]))
	}
	if herdr[1].Val("online") != false || objOf(herdr[1].Val("setup")).Val("phase") != "starting" {
		t.Fatalf("second %s", jsonx.MarshalString(herdr[1]))
	}
	if got := jsonx.MarshalString(herdr[len(herdr)-1]); got != `{"type":"herdr","online":true}` {
		t.Fatalf("last %s", got)
	}
}

func TestHubGreetsNewListener(t *testing.T) {
	r := newHubRig(t, snapsClient(paneSnap(t, "idle", "claude")), nil)
	r.hub.Start()
	r.clock.Advance(0)
	initial, leave := r.hub.Join(func(*jsonx.Object) {})
	leave()
	r.hub.Stop()
	if len(initial) != 2 || initial[0].Val("type") != "herdr" || initial[1].Val("type") != "snapshot" {
		t.Fatalf("initial %v", initial)
	}
}

func TestHubPaneExtrasRedecorate(t *testing.T) {
	r := newHubRig(t, snapsClient(paneSnap(t, "idle", "claude")), nil)
	titles := map[string]string{}
	r.hub.SetPaneExtras(func(id string, _ *jsonx.Object) *jsonx.Object {
		if s, ok := titles[id]; ok {
			o := jsonx.NewObject()
			o.Set("turn_title", s)
			return o
		}
		return nil
	})
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	titles["w1:p1"] = "Toast fits its text"
	r.hub.Redecorate()
	r.hub.Redecorate()
	r.hub.Stop()
	panes := firstPanes(r.of("snapshot"))
	if len(panes) != 2 || panes[0].Has("turn_title") || panes[1].Val("turn_title") != "Toast fits its text" || panes[1].Val("terminal_title_stripped") != "Fix the bug" {
		t.Fatalf("panes %v", panes)
	}
	if len(r.of("status")) != 0 {
		t.Fatal("status sent")
	}
}

// Redecorate calls that queue behind an apply share the next one, and
// each returns once an apply begun after it has run.
func TestHubRedecorateCoalesces(t *testing.T) {
	r := newHubRig(t, snapsClient(paneSnap(t, "idle", "claude")), nil)
	var mu sync.Mutex
	title, rounds := "", 0
	var hold chan struct{}
	entered := make(chan struct{}, 1)
	r.hub.SetPaneExtras(func(id string, _ *jsonx.Object) *jsonx.Object {
		if id != "w1:p1" {
			return nil
		}
		mu.Lock()
		rounds++
		s, h := title, hold
		hold = nil
		mu.Unlock()
		if h != nil {
			entered <- struct{}{}
			<-h
		}
		if s == "" {
			return nil
		}
		o := jsonx.NewObject()
		o.Set("turn_title", s)
		return o
	})
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	mu.Lock()
	title, rounds, hold = "first", 0, make(chan struct{})
	release := hold
	mu.Unlock()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); r.hub.Redecorate() }()
	<-entered
	mu.Lock()
	title = "last"
	mu.Unlock()
	const n = 20
	for range n {
		wg.Add(1)
		go func() { defer wg.Done(); r.hub.Redecorate() }()
	}
	for r.hub.redecorateAsked.Load() < n+1 {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	r.hub.Stop()
	mu.Lock()
	got := rounds
	mu.Unlock()
	if got != 2 {
		t.Fatalf("%d decorates for %d calls, want 2", got, n+1)
	}
	snaps := r.of("snapshot")
	panes := firstPanes(snaps[len(snaps)-1:])
	if len(panes) != 1 || panes[0].Val("turn_title") != "last" {
		t.Fatalf("panes %v", panes)
	}
}

func TestHubAgentExited(t *testing.T) {
	r := newHubRig(t, snapsClient(paneSnap(t, "working", "claude"), paneSnap(t, "idle", nil), paneSnap(t, "idle", nil), paneSnap(t, "working", "claude"), paneSnap(t, "done", "claude"), paneSnap(t, "idle", nil)), nil)
	r.join()
	r.hub.Start()
	for range 6 {
		r.clock.Advance(2 * time.Second)
	}
	r.hub.Stop()
	var got []string
	for _, p := range firstPanes(r.of("snapshot")) {
		a := "null"
		if e := objOf(p.Val("agent_exited")); e != nil {
			a, _ = e.Val("agent").(string)
		}
		got = append(got, a)
	}
	if strings.Join(got, ",") != "null,claude,null,null,null" {
		t.Fatalf("agent_exited %v", got)
	}
}

func TestHubMovesToLiveSocket(t *testing.T) {
	const live = "/run/live.sock"
	b := &fakeBackend{socket: hereSock, sockets: []string{hereSock, live}}
	b.snap = func(b *fakeBackend) (*jsonx.Object, error) {
		if b.socket != live {
			return nil, errors.New("connect ECONNREFUSED")
		}
		return paneSnap(t, "idle", "claude"), nil
	}
	r := newHubRig(t, b, nil)
	r.hub.Start()
	r.clock.Advance(0)
	r.hub.Stop()
	if !r.hub.Online() || b.Socket() != live {
		t.Fatalf("online %v socket %s", r.hub.Online(), b.Socket())
	}
}

func failingClient(t *testing.T, fail *error) *fakeBackend {
	return &fakeBackend{socket: hereSock, sockets: []string{hereSock}, snap: func(*fakeBackend) (*jsonx.Object, error) {
		if *fail != nil {
			return nil, *fail
		}
		return paneSnap(t, "idle", "claude"), nil
	}}
}

// alma-releases#794: one slow read put up "herdr isn't running" beside a
// Herdr Core that was up.
func TestHubOfflineGrace(t *testing.T) {
	var fail error
	r := newHubRig(t, failingClient(t, &fail), nil)
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	if !r.hub.Online() {
		t.Fatal("offline at first")
	}
	fail = errors.New("session.snapshot timed out")
	r.clock.Advance(10 * time.Second)
	if !r.hub.Online() || r.hub.CurrentSnapshot() == nil {
		t.Fatal("offline after 10 s of failed reads")
	}
	fail = nil
	r.clock.Advance(2 * time.Second)
	if !r.hub.Online() {
		t.Fatal("offline after a good read")
	}
	for _, m := range r.of("herdr") {
		if m.Val("online") == false {
			t.Fatal("said offline")
		}
	}
	fail = errors.New("session.snapshot timed out")
	r.clock.Advance(20 * time.Second)
	r.hub.Stop()
	why, _ := r.hub.WhyOffline()
	if r.hub.Online() || !strings.Contains(why, "timed out") {
		t.Fatalf("online %v why %q", r.hub.Online(), why)
	}
}

func TestHubOfflineWhenRefused(t *testing.T) {
	var fail error
	r := newHubRig(t, failingClient(t, &fail), nil)
	r.hub.Start()
	r.clock.Advance(0)
	if !r.hub.Online() {
		t.Fatal("offline at first")
	}
	fail = errors.New("connect ECONNREFUSED " + hereSock)
	r.clock.Advance(2 * time.Second)
	r.hub.Stop()
	if r.hub.Online() {
		t.Fatal("online after a refused read")
	}
}

const missingSock = "/home/u/.config/herdr-missing/herdr.sock"

func TestHubNoSocket(t *testing.T) {
	b := &fakeBackend{socket: missingSock, sockets: []string{missingSock}, snap: func(*fakeBackend) (*jsonx.Object, error) { return nil, nil }}
	r := newHubRig(t, b, nil)
	r.hub.Start()
	r.clock.Advance(0)
	initial, _ := r.hub.Join(func(*jsonx.Object) {})
	r.hub.Stop()
	if got := jsonx.MarshalString(initial[0]); got != `{"type":"herdr","online":false,"reason":"No herdr socket at ~/.config/herdr-missing/herdr.sock"}` {
		t.Fatalf("initial %s", got)
	}
	if b.snapshotCalls() != 0 {
		t.Fatal("snapshot read")
	}
}

const corePaneJS = `{"pane_id":"hc:t1","tab_id":"hc:tb1","workspace_id":"hc:sp1","agent":"claude","agent_status":"idle"}`

func coreClient(t *testing.T, fail *error) *fakeBackend {
	return &fakeBackend{socket: hereSock, sockets: []string{hereSock}, snap: func(*fakeBackend) (*jsonx.Object, error) {
		if fail != nil && *fail != nil {
			return nil, *fail
		}
		return jobj(t, `{"workspaces":[],"tabs":[],"panes":[`+corePaneJS+`],"layouts":[]}`), nil
	}}
}

func TestHubCoreBesideOld(t *testing.T) {
	core := coreClient(t, nil)
	old := &fakeBackend{socket: missingSock, sockets: []string{missingSock}}
	r := newHubRig(t, old, core)
	r.hub.Start()
	r.clock.Advance(0)
	herdr, c := r.hub.Backends()
	if !r.hub.Online() || herdr || !c {
		t.Fatalf("online %v backends %v %v", r.hub.Online(), herdr, c)
	}
	if got := jsonx.MarshalString(r.hub.CurrentSnapshot().Val("panes")); got != "["+corePaneJS+"]" {
		t.Fatalf("panes %s", got)
	}
	if core.subscribes != 1 || old.subscribes != 0 {
		t.Fatalf("subscribes core %d old %d", core.subscribes, old.subscribes)
	}

	// Both answering: the old herdr's panes come first.
	both := newHubRig(t, snapsClient(paneSnap(t, "working", "claude")), core)
	both.hub.Start()
	both.clock.Advance(0)
	r.hub.Stop()
	both.hub.Stop()
	if ids := strings.Join(paneIDs(both.hub.CurrentSnapshot()), ","); ids != "w1:p1,hc:t1" {
		t.Fatalf("panes %s", ids)
	}
}

// herdr chat emptied out: a backend's panes stay through a read of it that
// failed for a moment while the other answered.
func TestHubHoldsBackendPanes(t *testing.T) {
	var fail error
	r := newHubRig(t, snapsClient(paneSnap(t, "idle", "claude")), coreClient(t, &fail))
	ids := func() string { return strings.Join(paneIDs(r.hub.CurrentSnapshot()), ",") }
	r.hub.Start()
	r.clock.Advance(0)
	steps := []struct {
		fail error
		d    time.Duration
		want string
	}{
		{nil, 0, "w1:p1,hc:t1"},
		{errors.New("session.snapshot timed out"), 2 * time.Second, "w1:p1,hc:t1"},
		{nil, 2 * time.Second, "w1:p1,hc:t1"},
		{errors.New("session.snapshot timed out"), 20 * time.Second, "w1:p1"},
		{nil, 2 * time.Second, "w1:p1,hc:t1"},
		{errors.New("connect ECONNREFUSED " + hereSock), 2 * time.Second, "w1:p1"},
	}
	for i, s := range steps {
		fail = s.fail
		r.clock.Advance(s.d)
		if got := ids(); got != s.want {
			t.Fatalf("step %d: %s, want %s", i, got, s.want)
		}
	}
	r.hub.Stop()
}

func TestHubQuietAboutMissingCore(t *testing.T) {
	const coreMissing = "/home/u/.local/state/herdr-core-missing/default.sock"
	old := &fakeBackend{socket: missingSock, sockets: []string{missingSock}}
	core := &fakeBackend{socket: coreMissing, sockets: []string{coreMissing}}
	r := newHubRig(t, old, core)
	r.hub.Start()
	r.clock.Advance(0)
	r.hub.Stop()
	if why, _ := r.hub.WhyOffline(); why != "No herdr socket at ~/.config/herdr-missing/herdr.sock" {
		t.Fatalf("why %q", why)
	}
	if core.snapshotCalls() != 0 {
		t.Fatal("core read")
	}
}

// coreTitleRig is hub.test.ts coreHub(): herdr-core with one pi pane whose
// title a spinner turns in (X: @stlomib, CPU over 100% with several agents
// working).
func coreTitleRig(t *testing.T) (*hubRig, *fakeBackend, func(string)) {
	var mu sync.Mutex
	title := "π ⠋ alma"
	core := &fakeBackend{socket: hereSock, sockets: []string{hereSock}}
	core.snap = func(*fakeBackend) (*jsonx.Object, error) {
		mu.Lock()
		defer mu.Unlock()
		o := jobj(t, `{"workspaces":[],"tabs":[],"panes":[{"pane_id":"hc:t1","terminal_id":"t1","tab_id":"hc:tb1","workspace_id":"hc:sp1","agent":"pi","agent_status":"working"}],"layouts":[]}`)
		objOf(o.Val("panes").([]any)[0]).Set("terminal_title", title)
		return o, nil
	}
	old := &fakeBackend{socket: missingSock, sockets: []string{missingSock}}
	r := newHubRig(t, old, core)
	setTitle := func(s string) {
		mu.Lock()
		title = s
		mu.Unlock()
		p := jsonx.NewObject()
		p.Set("terminal", "t1")
		p.Set("type", "title")
		d := jsonx.NewObject()
		d.Set("title", s)
		p.Set("data", d)
		core.emit("title", p)
	}
	return r, core, setTitle
}

func (b *fakeBackend) resetCalls() {
	b.mu.Lock()
	b.calls = 0
	b.mu.Unlock()
}

func TestHubSpinnerTitleReadsOnceASecond(t *testing.T) {
	r, core, setTitle := coreTitleRig(t)
	r.join()
	r.hub.Start()
	r.clock.Advance(0)
	setTitle("π ⠋ alma")
	r.clock.Advance(200 * time.Millisecond)
	core.resetCalls()
	r.mu.Lock()
	r.got = nil
	r.mu.Unlock()
	frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	for i := range 100 {
		setTitle("π " + string(frames[i%len(frames)]) + " alma")
		r.clock.Advance(100 * time.Millisecond)
	}
	r.hub.Stop()
	if n := core.snapshotCalls(); n < 5 || n > 12 {
		t.Fatalf("%d reads in 10 s of a spinner", n)
	}
	if n := len(r.of("snapshot")); n > 12 {
		t.Fatalf("%d snapshots sent", n)
	}
}

func TestHubTitleWordsReadAtOnce(t *testing.T) {
	r, core, setTitle := coreTitleRig(t)
	r.hub.Start()
	r.clock.Advance(0)
	setTitle("π ⠋ alma")
	r.clock.Advance(200 * time.Millisecond)
	core.resetCalls()
	setTitle("π ! alma") // omp waits on the person
	r.clock.Advance(150 * time.Millisecond)
	if n := core.snapshotCalls(); n != 1 {
		t.Fatalf("reads %d, want 1", n)
	}
	setTitle("π ⠙ Port the store")
	r.clock.Advance(150 * time.Millisecond)
	if n := core.snapshotCalls(); n != 2 {
		t.Fatalf("reads %d, want 2", n)
	}
	p := jsonx.NewObject()
	p.Set("terminal", "t1")
	p.Set("type", "status")
	p.Set("data", jsonx.NewObject())
	core.emit("status", p)
	r.clock.Advance(150 * time.Millisecond)
	if n := core.snapshotCalls(); n != 3 {
		t.Fatalf("reads %d, want 3", n)
	}
	r.hub.Stop()
}

// TestHubEventStreamBackoff: a stream that drops reopens on the first
// read after its backoff, which doubles up to 15 s.
func TestHubEventStreamBackoff(t *testing.T) {
	b := snapsClient(paneSnap(t, "idle", "claude"))
	var mu sync.Mutex
	var opened []time.Time
	var closeLast func(error)
	r := newHubRig(t, b, nil)
	b.onSubscribe = func(onClose func(error)) {
		mu.Lock()
		opened = append(opened, r.clock.Now())
		closeLast = onClose
		mu.Unlock()
	}
	r.hub.Start()
	r.clock.Advance(0)
	for range 3 {
		mu.Lock()
		c := closeLast
		mu.Unlock()
		c(errors.New("herdr closed the event stream"))
		r.clock.Advance(6 * time.Second)
	}
	r.hub.Stop()
	start := opened[0]
	var at []string
	for _, o := range opened {
		at = append(at, o.Sub(start).String())
	}
	// Dropped at 0 s: open again after 1 s (the read at 2 s); at 6 s, after
	// 2 s (8 s); at 12 s, after 4 s (16 s).
	if got := strings.Join(at, " "); got != "0s 2s 8s 16s" {
		t.Fatalf("opened at %s", got)
	}
}

// TestOldClientWire runs OldClient against a unix socket that speaks
// herdr's JSON lines: session.snapshot, an error, and events.subscribe.
func TestOldClientWire(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "hub")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no unix sockets:", err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var methods []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				line, err := bufio.NewReader(c).ReadString('\n')
				if err != nil {
					return
				}
				req := jobj(t, line)
				m, _ := req.Val("method").(string)
				mu.Lock()
				methods = append(methods, m+" "+jsonx.ToString(req.Val("id")))
				mu.Unlock()
				switch m {
				case "session.snapshot":
					c.Write([]byte(`{"id":"x","result":{"snapshot":{"panes":[]}}}` + "\n"))
				case "events.subscribe":
					subs, _ := objOf(req.Val("params")).Val("subscriptions").([]any)
					if len(subs) != len(topologyEvents) {
						return
					}
					c.Write([]byte(`{"id":"x","result":{}}` + "\n" + `not json` + "\n" + `{"event":"tab.created"}` + "\n"))
					time.Sleep(50 * time.Millisecond)
				default:
					c.Write([]byte(`{"id":"x","error":{"code":"nope","message":"no such method"}}` + "\n"))
				}
			}(c)
		}
	}()
	c := NewOldClient(func() []string { return []string{sock} }, "")
	snap, err := c.Snapshot(t.Context())
	if err != nil || jsonx.MarshalString(snap) != `{"panes":[]}` {
		t.Fatalf("snapshot %v %v", snap, err)
	}
	_, err = c.Call("pane.nope", nil, time.Second)
	var re *RPCError
	if !errors.As(err, &re) || re.Code != "nope" || re.Message != "no such method" {
		t.Fatalf("error %v", err)
	}
	events := make(chan string, 4)
	closed := make(chan error, 1)
	c.Subscribe(func(e string, _ *jsonx.Object) { events <- e }, func(err error) { closed <- err })
	select {
	case e := <-events:
		if e != "tab.created" {
			t.Fatalf("event %s", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}
	select {
	case err := <-closed:
		if err == nil || err.Error() != "herdr closed the event stream" {
			t.Fatalf("closed %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream not closed")
	}
	mu.Lock()
	sort.Strings(methods)
	got := strings.Join(methods, ",")
	mu.Unlock()
	if got != "events.subscribe alma:3,pane.nope alma:2,session.snapshot alma:1" {
		t.Fatalf("methods %s", got)
	}
}
