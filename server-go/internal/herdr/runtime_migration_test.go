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

// The runtime tells the move's state on each snapshot once, and gives the
// move what the service knows of its panes.
func TestRuntimeMigration(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	transcript := filepath.Join(home, ".claude", "projects", "-w", rtSession+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"user","uuid":"u1","cwd":"/w","message":{"role":"user","content":"hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	written := time.UnixMilli(1_700_000_000_000)
	if err := os.Chtimes(transcript, written, written); err != nil {
		t.Fatal(err)
	}
	snap := jobj(t, `{"panes":[
		{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"}},
		{"pane_id":"w1:p2","tab_id":"w1:t2","workspace_id":"w1","focused":true,"cwd":"/w"}],
		"tabs":[{"tab_id":"w1:t1","workspace_id":"w1"},{"tab_id":"w1:t2","workspace_id":"w1"}],
		"workspaces":[{"workspace_id":"w1","label":"w"}]}`)
	clock := newFakeClock()
	timers := &runtimeTimers{}
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             snapsClient(snap),
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now:             func() float64 { return 1_800_000_000_000 },
		After:           timers.after,
		Every:           timers.everyMs,
		Getenv:          func(string) string { return "" },
		Home:            home,
		Lsof:            noLsof,
		ClaudeProcesses: noClaudes,
		Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
	})
	if r.Setup != nil || r.Migration == nil {
		t.Fatal("no Herdr Core: no setup, but a migration")
	}
	if r.Migration.o.AutoFile != filepath.Join(dir, "herdr-migrate-auto") {
		t.Fatalf("auto file %q", r.Migration.o.AutoFile)
	}
	var mu sync.Mutex
	var told []string
	_, leave := r.Hub.Join(func(msg *jsonx.Object) {
		if msg.Val("type") == "migrate" {
			mu.Lock()
			told = append(told, jsonx.MarshalString(msg))
			mu.Unlock()
		}
	})
	defer leave()
	r.Start()
	defer r.Stop()
	for range 3 {
		clock.Advance(2 * time.Second)
		r.Listener.Wait()
	}
	mu.Lock()
	if len(told) != 1 || told[0] != `{"type":"migrate","legacy":2,"core":"unsupported"}` {
		mu.Unlock()
		t.Fatalf("migrate messages %q", told)
	}
	mu.Unlock()

	pane := func(id string) *jsonx.Object {
		for _, p := range objsIn(ccGet(r.Hub.CurrentSnapshot(), "panes")) {
			if p.Val("pane_id") == id {
				return p
			}
		}
		t.Fatalf("no pane %s", id)
		return nil
	}
	o := r.Migration.o
	// Last active: the session file's write, or a later use.
	if got := o.LastActive(pane("w1:p1")); got != 1_700_000_000_000 {
		t.Fatalf("last active %v", got)
	}
	r.Use.SetLastUsed("w1:p1", 1_700_000_005_000)
	if got := o.LastActive(pane("w1:p1")); got != 1_700_000_005_000 {
		t.Fatalf("last active after use %v", got)
	}
	r.Use.SetLastUsed("w1:p2", 1_700_000_009_000)
	if got := o.LastActive(pane("w1:p2")); got != 1_700_000_009_000 {
		t.Fatalf("a shell's last active %v", got)
	}
	// In use: focused, or held while it moves.
	if o.InUse(pane("w1:p1")) || !o.InUse(pane("w1:p2")) {
		t.Fatal("in use")
	}
	o.Holding("w1:p1", true)
	if !o.InUse(pane("w1:p1")) || !r.Restarting("w1:p1") {
		t.Fatal("held, not in use")
	}
	o.Holding("w1:p1", false)
	if o.InUse(pane("w1:p1")) {
		t.Fatal("still held")
	}
	// A moved pane's use is forgotten.
	o.Moved(MigrateMoved{FromPane: "w1:p1", ToPane: "c1"})
	if r.Use.LastUsed("w1:p1") != 0 {
		t.Fatal("the moved pane is still used")
	}
	// What a pane put to sleep starts again with.
	if _, ok := o.Asleep("w1:p1"); ok {
		t.Fatal("awake pane asleep")
	}
	r.Sleep.Add(jobj(t, `{"pane_id":"w1:p1","asleep":true,"agent":"claude","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"},"args":["--model","opus"],"cwd":"/w"}`))
	launch, ok := o.Asleep("w1:p1")
	if !ok || launch.Agent != "claude" || launch.Session != rtSession || strings.Join(launch.Flags, " ") != "--model opus" || launch.Cwd != "/w" {
		t.Fatalf("asleep %+v %v", launch, ok)
	}
	r.Sleep.Add(jobj(t, `{"pane_id":"w1:p3","asleep":true,"agent":"aider","agent_session":{"agent":"aider","kind":"id","value":"s"}}`))
	if _, ok := o.Asleep("w1:p3"); ok {
		t.Fatal("an agent that can't resume is asleep")
	}
	o.ForgetAsleep("w1:p1")
	if r.Sleep.Has("w1:p1") {
		t.Fatal("not forgotten")
	}
	// This server holds the sweep; the shared folder is under home.
	if !o.MaySweep() {
		t.Fatal("may not sweep")
	}
	if _, err := os.Stat(filepath.Join(HerdrSharedDir(home), "sweep.json")); err != nil {
		t.Fatal(err)
	}

	// "Move what settles" comes back after a restart.
	if err := os.WriteFile(filepath.Join(dir, "herdr-migrate-auto"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	again := NewRuntime(RuntimeOptions{DataDir: dir, Old: snapsClient(nil), NoCore: true, Getenv: func(string) string { return "" }, Home: home, Lsof: noLsof, ClaudeProcesses: noClaudes})
	if !again.Migration.Auto() {
		t.Fatal("auto not read back")
	}
	// A test's herdr session keeps nothing and sweeps nothing by itself.
	session := NewRuntime(RuntimeOptions{DataDir: dir, Session: "s1", Getenv: func(string) string { return "" }, Home: home, Lsof: noLsof, ClaudeProcesses: noClaudes})
	if session.Migration.o.AutoFile != "" || session.Migration.Auto() || session.Migration.CoreStatus() != "unsupported" {
		t.Fatal("session migration")
	}
}

func TestRuntimeMigrationMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, line := range []string{
		"this.migrateAutoFile = session ? null : path.join(options.dataDir, 'herdr-migrate-auto');",
		"void this.migrateSettled();",
		"if (message.type === 'snapshot') {\n                this.announceMigrate();",
		"this.hub.announce();\n                      this.announceMigrate();",
		"return Math.max(this.lastUsed.get(id) ?? 0, (p.agent && this.lastActive(p)) || 0);",
		"return Math.max(this.lastUsed.get(p.pane_id) ?? 0, fs.statSync(file).mtimeMs, sideFolderMtime(file));",
		"inUse: id => !!panes.get(id)?.focused || this.viewers.has(id) || this.restarting.has(id) || this.sleepOps.has(id) || this.waking.has(id),",
		"if (!e?.asleep || !e.agent_session.value || !isResumable(e.agent)) return null;",
		"return { agent: e.agent, session: e.agent_session.value, flags: e.args, cwd: e.cwd };",
		"background: async id => (await this.backgroundOf(id)).map(p => p.command),",
		"this.lastUsed.delete(m.from_pane);",
		"return claimSweep(path.join(this.sharedDir, 'sweep.json'), { pid: process.pid, primary: !process.env.ALMA_DATA_DIR }, Date.now(), pidAlive);",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("index.ts no longer has %q", line)
		}
	}
}
