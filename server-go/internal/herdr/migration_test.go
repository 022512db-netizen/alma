package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type fakeMigSetup struct {
	binary            string
	started, installs int
	ok                bool
	state             SetupState
}

func (s *fakeMigSetup) Binary() string    { return s.binary }
func (s *fakeMigSetup) Start() bool       { s.started++; return s.ok }
func (s *fakeMigSetup) Install() bool     { s.installs++; return s.ok }
func (s *fakeMigSetup) State() SetupState { return s.state }

// migRig is a Migration over the golden's "a shell moves": three
// snapshots a kick steps through, then one where only Herdr Core is left.
type migRig struct {
	mu     sync.Mutex
	snaps  []any
	at     int
	sent   []string
	core   bool
	checks int
	pauses int
	kicks  int
	warns  []string
	moved  []string
}

func newMigRig(t *testing.T) (*migRig, *jsonx.Object) {
	t.Helper()
	raw, err := os.ReadFile("testdata/migrate-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, cv := range asList(ccGet(doc, "cases")) {
		c := objOf(cv)
		if c.Val("name") == "a shell moves" {
			return &migRig{snaps: asList(c.Val("snaps")), core: true}, c
		}
	}
	t.Fatal("no case")
	return nil, nil
}

func (r *migRig) options(c *jsonx.Object, setup MigrationSetup, autoFile string) MigrationOptions {
	answer := migAnswerer(objOf(c.Val("calls")))
	return MigrationOptions{
		Setup:    setup,
		Online:   func() bool { return true },
		Snapshot: func() any { r.mu.Lock(); defer r.mu.Unlock(); return r.snaps[r.at] },
		Backends: func() (bool, bool) { r.mu.Lock(); defer r.mu.Unlock(); return true, r.core },
		Check:    func() bool { r.mu.Lock(); defer r.mu.Unlock(); r.checks++; return true },
		Notify: func(msg *jsonx.Object) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.sent = append(r.sent, jsonx.MarshalString(msg))
		},
		Kick: func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.kicks++
			if r.at+1 < len(r.snaps) {
				r.at++
			}
		},
		AutoFile: autoFile,
		Deps: func() AgentDeps {
			return AgentDeps{
				Call: func(method string, params any, _ time.Duration) (any, error) { return answer(method, params) },
				// Recorded only: no process is signalled.
				Kill:  func(float64, string) {},
				Pause: func(int) {},
			}
		},
		Moved:   func(m MigrateMoved) { r.moved = append(r.moved, m.FromPane+">"+m.ToPane) },
		Now:     func() float64 { return 1_000_000_000_000 },
		Pause:   func(int) { r.mu.Lock(); defer r.mu.Unlock(); r.pauses++ },
		RandHex: func() string { return "8" },
		Warn:    func(f string, a ...any) { r.warns = append(r.warns, f) },
	}
}

func (r *migRig) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.sent) - 1; i >= 0; i-- {
		if strings.HasPrefix(r.sent[i], `{"type":"migrate"`) {
			return r.sent[i]
		}
	}
	return ""
}

func TestMigrationMessage(t *testing.T) {
	r, c := newMigRig(t)
	m := NewMigration(r.options(c, nil, ""))
	if got := jsonx.MarshalString(m.Message()); got != `{"type":"migrate","legacy":1,"core":"unsupported"}` {
		t.Fatalf("no core: %s", got)
	}
	setup := &fakeMigSetup{state: SetupState{Phase: "missing"}}
	m = NewMigration(r.options(c, setup, ""))
	if got := jsonx.MarshalString(m.Message()); got != `{"type":"migrate","legacy":1,"core":"running"}` {
		t.Fatalf("core up: %s", got)
	}
	r.core = false
	if got := jsonx.MarshalString(m.Message()); got != `{"type":"migrate","legacy":1,"core":"missing"}` {
		t.Fatalf("core down: %s", got)
	}
	o := r.options(c, setup, "")
	o.Online = func() bool { return false }
	if got := jsonx.MarshalString(NewMigration(o).Message()); got != `{"type":"migrate","legacy":0,"core":"missing"}` {
		t.Fatalf("offline: %s", got)
	}
	// Stuck chats: the ones still here, in the order they gave up.
	m.gaveUp = map[string]MigrateSkipped{
		"p1":   {PaneID: "p1", Title: "api", Reason: "failed", Message: "boom"},
		"gone": {PaneID: "gone", Title: "x", Reason: "unsupported"},
	}
	m.gaveUpKeys = []string{"gone", "p1"}
	if got := jsonx.MarshalString(m.Message()); got != `{"type":"migrate","legacy":1,"core":"missing","stuck":[{"pane_id":"p1","title":"api","reason":"failed","message":"boom"}]}` {
		t.Fatalf("stuck: %s", got)
	}
	// Announce sends only what changed.
	m.Announce()
	m.Announce()
	if len(r.sent) != 1 {
		t.Fatalf("announced %d times: %v", len(r.sent), r.sent)
	}
	r.core = true
	m.Announce()
	if len(r.sent) != 2 || !strings.Contains(r.sent[1], `"core":"running"`) {
		t.Fatalf("after a change: %v", r.sent)
	}
}

func TestMigrationToCore(t *testing.T) {
	r, c := newMigRig(t)
	dir := t.TempDir()
	auto := filepath.Join(dir, "herdr-migrate-auto")
	setup := &fakeMigSetup{}
	m := NewMigration(r.options(c, setup, auto))
	if m.Auto() {
		t.Fatal("auto with no file")
	}
	done, err := m.ToCore(nil)
	if err != nil {
		t.Fatal(err)
	}
	if done.Moved != 1 || done.Done != 1 || done.Running {
		t.Fatalf("done: %s", jsonx.MarshalString(done.JS()))
	}
	// Asked by the user: what is still at work moves once it settles, and
	// that is kept across restarts.
	if !m.Auto() {
		t.Fatal("not auto")
	}
	if _, err := os.Stat(auto); err != nil {
		t.Fatalf("auto file: %v", err)
	}
	if !NewMigration(r.options(c, setup, auto)).Auto() {
		t.Fatal("auto not read back")
	}
	if strings.Join(r.moved, ",") != "p1>hc:p9" {
		t.Fatalf("moved: %v", r.moved)
	}
	var moved, first string
	for _, s := range r.sent {
		if strings.HasPrefix(s, `{"type":"moved"`) {
			moved = s
		}
		if first == "" && strings.Contains(s, `"state"`) {
			first = s
		}
	}
	if moved != `{"type":"moved","moved":{"from_pane":"p1","from_tab":"t1","from_workspace":"w1","to_pane":"hc:p9","to_tab":"hc:t9","to_workspace":"hc:w1"}}` {
		t.Fatalf("moved message: %s", moved)
	}
	if first != `{"type":"migrate","legacy":1,"core":"running","state":{"running":true,"total":1,"done":0,"moved":0,"skipped":[]},"auto":true}` {
		t.Fatalf("first state: %s", first)
	}
	if got := r.last(); !strings.Contains(got, `"running":false`) || !strings.Contains(got, `"finished_at":1000000000000`) {
		t.Fatalf("last: %s", got)
	}
	if m.Running() {
		t.Fatal("still running")
	}
	// The old herdr has nothing left: no more moving by itself.
	r.snaps = append(r.snaps, obj("panes", []any{obj("pane_id", "hc:p9", "tab_id", "hc:t9", "workspace_id", "hc:w1")}))
	r.at = len(r.snaps) - 1
	if n := m.Settled(); n != 0 || m.Auto() {
		t.Fatalf("settled %d, auto %v", n, m.Auto())
	}
	if _, err := os.Stat(auto); !os.IsNotExist(err) {
		t.Fatalf("auto file kept: %v", err)
	}
	if !strings.HasSuffix(r.last(), `"finished_at":1000000000000}}`) {
		t.Fatalf("auto still shown: %s", r.last())
	}
}

func TestMigrationNoCore(t *testing.T) {
	r, c := newMigRig(t)
	m := NewMigration(r.options(c, nil, ""))
	_, err := m.ToCore(nil)
	if re, ok := err.(*RPCError); !ok || re.Code != "unsupported" {
		t.Fatalf("err %v", err)
	}
	// The catch's spread: error, then finished_at.
	if got := r.last(); got != `{"type":"migrate","legacy":1,"core":"unsupported","state":{"running":false,"total":1,"done":0,"moved":0,"skipped":[],"error":"Herdr Core is not available here","finished_at":1000000000000},"auto":true}` {
		t.Fatalf("failed: %s", got)
	}
	// Herdr Core installs but never answers: fifteen seconds, then its
	// setup's error.
	setup := &fakeMigSetup{ok: true, state: SetupState{Phase: "failed", Error: "exec format error"}}
	r.core = false
	m = NewMigration(r.options(c, setup, ""))
	_, err = m.ToCore(nil)
	if re, ok := err.(*RPCError); !ok || re.Code != "herdr_unavailable" || re.Message != "exec format error" {
		t.Fatalf("err %v", err)
	}
	if setup.installs != 1 || setup.started != 0 || r.checks != 30 || r.pauses != 30 {
		t.Fatalf("installs %d starts %d checks %d pauses %d", setup.installs, setup.started, r.checks, r.pauses)
	}
	// With a binary it starts instead; a failed start doesn't wait.
	setup = &fakeMigSetup{binary: "/x/herdr-core", state: SetupState{Phase: "stopped"}}
	r.checks = 0
	m = NewMigration(r.options(c, setup, ""))
	_, err = m.ToCore(nil)
	if re, ok := err.(*RPCError); !ok || re.Message != "Herdr Core didn't start" || setup.started != 1 || r.checks != 0 {
		t.Fatalf("err %v starts %d checks %d", err, setup.started, r.checks)
	}
}

func TestMigrationOneAtATime(t *testing.T) {
	r, c := newMigRig(t)
	o := r.options(c, &fakeMigSetup{}, "")
	inner := o.Deps
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	o.Deps = func() AgentDeps {
		d := inner()
		call := d.Call
		d.Call = func(method string, params any, to time.Duration) (any, error) {
			once.Do(func() { close(entered); <-release })
			return call(method, params, to)
		}
		return d
	}
	m := NewMigration(o)
	first := make(chan MigrateState)
	go func() { s, _ := m.ToCore(nil); first <- s }()
	<-entered
	if !m.Running() || m.Settled() != 0 || m.FoldSameNamed() != 0 {
		t.Fatal("a second move while one runs")
	}
	waits := make(chan struct{})
	m.waiting = func() { close(waits) }
	second := make(chan MigrateState)
	go func() { s, _ := m.ToCore(nil); second <- s }()
	<-waits
	close(release)
	a, b := <-first, <-second
	if jsonx.MarshalString(a.JS()) != jsonx.MarshalString(b.JS()) || a.Moved != 1 {
		t.Fatalf("first %s second %s", jsonx.MarshalString(a.JS()), jsonx.MarshalString(b.JS()))
	}
}

func TestMigrationSettled(t *testing.T) {
	r, c := newMigRig(t)
	o := r.options(c, &fakeMigSetup{}, "")
	busy := true
	o.InUse = func(p *jsonx.Object) bool { return busy }
	o.LastActive = func(p *jsonx.Object) float64 { return 0 }
	m := NewMigration(o)
	if m.Settled() != 0 || len(r.sent) != 0 {
		t.Fatal("moved without being asked")
	}
	m.auto = true
	if m.Settled() != 0 || r.kicks != 0 {
		t.Fatal("moved a chat in use")
	}
	busy = false
	sweep := false
	o.MaySweep = func() bool { return sweep }
	m.o = o
	if m.Settled() != 0 || r.kicks != 0 {
		t.Fatal("moved on a machine that may not sweep")
	}
	sweep = true
	if n := m.Settled(); n != 1 {
		t.Fatalf("settled moved %d", n)
	}
	// A move by itself keeps "move what settles" on while chats are left.
	if !m.Auto() {
		t.Fatal("auto off")
	}
}

// TestMigrationMirrorsNode: the parts of index.ts this port follows.
func TestMigrationMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"const stuck = [...this.migrateGaveUp.values()].filter(s => here.has(s.pane_id));",
		"legacy: snap ? legacyCount(snap) : 0,",
		"...(this.migration ? { state: this.migration } : {}),",
		"...(stuck.length ? { stuck } : {}),",
		"if (!this.core || this.migrationRun || !this.hub.backends().core) return 0;",
		"if (!this.migrateAuto || this.tuiFirst() || this.migrationRun || !this.hub.isOnline() || !this.hub.backends().core) return 0;",
		"quietMs: 5 * 60_000,",
		"if (!plan.length || !this.maySweep()) return 0;",
		"if (json === this.migrateSent) return;",
		"this.migrateGaveUp.clear();",
		"const ok = this.setup.binary() ? await this.setup.start() : await this.setup.install();",
		`throw new HerdrRpcError('herdr_unavailable', this.setup.state().error || "Herdr Core didn't start");`,
		"throw new HerdrRpcError('unsupported', 'Herdr Core is not available here');",
		"this.hub.notify({ type: 'moved', moved: m });",
		"for (const sk of done.skipped) if (sk.reason === 'unsupported' || sk.reason === 'failed') this.migrateGaveUp.set(sk.pane_id, sk);",
		"if (!legacyCount(this.hub.currentSnapshot())) this.setMigrateAuto(false);",
		"this.migration = { ...(this.migration ?? begin), running: false, current: undefined, error: err instanceof Error ? err.message : String(err), finished_at: Date.now() };",
		"for (let i = 0; i < 30; i++) {\n            if ((await this.hub.check()) && this.hub.backends().core) return true;\n            await new Promise(r => setTimeout(r, 500));",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("index.ts no longer has %q", want)
		}
	}
}
