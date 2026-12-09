package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/skills"
)

// g143Skills is the skills' Node bridge: the bundled skills' folder.
type g143Skills struct{ dir string }

func (g g143Skills) SkillsEnv(context.Context) (string, error) { return g.dir, nil }
func (g g143Skills) SkillsRemoteScan(context.Context, string, string) ([]any, error) {
	return nil, nil
}
func (g g143Skills) SkillsEffect(context.Context, *jsonx.Object) error { return nil }

// g143Setup is Herdr Core's setup: its binary and the last start's error.
type g143Setup struct{ bin, err string }

func (g g143Setup) Binary() string          { return g.bin }
func (g g143Setup) Start() bool             { return false }
func (g g143Setup) Install() bool           { return false }
func (g g143Setup) State() herdr.SetupState { return herdr.SetupState{Phase: "idle", Error: g.err} }

func g143Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Object)
}

// g144State is what serveHerdrState answers Node.
func g144State(t *testing.T, s *Server) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.serveHerdrState(w, httptest.NewRequest(http.MethodPost, herdrStatePath, strings.NewReader("{}")))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatal(w.Code, w.Header())
	}
	return w.Body.String()
}

// G143: with herdr on Go, the personal agent asks Go whether herdr is
// available and which chats it follows; Node's service is not running.
func TestG143HerdrReads(t *testing.T) {
	db := routetest.DB(t, crystalReadsSchema)
	mustExec(t, db, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`)
	s := &Server{db: db}
	var mu sync.Mutex
	var ops []string
	h := &personal.NodeHost{DB: s.DB, Call: func(_ context.Context, body any, _ bool) (any, error) {
		mu.Lock()
		ops = append(ops, body.(*jsonx.Object).String())
		mu.Unlock()
		if body.(*jsonx.Object).Val("op") == "herdrChats" {
			return []any{"node"}, nil
		}
		return false, nil
	}, GoHerdrAvailable: s.herdrGoCoding, GoHerdrChats: s.herdrGoChats}
	asked := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(ops, "\n")
	}
	ctx := context.Background()

	// Herdr on Node: Node answers.
	if _, ok := s.herdrGoAvailable(ctx); ok {
		t.Fatal("answered without the runtime")
	}
	if _, ok := s.herdrGoChats(ctx); ok {
		t.Fatal("answered without the runtime")
	}
	if h.HerdrAvailable(ctx) || !strings.Contains(asked(), `"op":"herdrAvailable"`) {
		t.Fatal(asked())
	}
	if c, err := h.HerdrChats(ctx); err != nil || jsonx.MarshalString(c) != `["node"]` {
		t.Fatal(c, err)
	}

	if got := g144State(t, s); got != `{"available":false,"working":0}` {
		t.Fatal(got)
	}

	// Herdr on Go, not running yet.
	snap, _ := jsonx.Parse([]byte(`{"workspaces":[{"workspace_id":"w1","label":"Alma"}],"panes":[
		{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"working","cwd":"/w1","turn_title":"Fix login"},
		{"pane_id":"w1:p2","tab_id":"w1:t2","workspace_id":"w1","agent":"codex","agent_status":"idle","cwd":"/w1"}]}`))
	old := &g136Old{snap: snap.(*jsonx.Object)}
	data := t.TempDir()
	rt := herdr.NewRuntime(herdr.RuntimeOptions{
		DataDir:         filepath.Join(data, "herdr"),
		Old:             old,
		NoCore:          true,
		Hub:             herdr.HerdrHubOptions{Present: func(p string) bool { return p == "/x/herdr.sock" }},
		Getenv:          func(string) string { return "" },
		Home:            t.TempDir(),
		Now:             func() float64 { return 1000 },
		Lsof:            func(...string) string { return "" },
		ClaudeProcesses: func(context.Context) []string { return nil },
		ClaudeDirs:      func() []string { return nil },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o herdr.SessionNamersOptions) herdr.SessionNamersOptions { return o },
	})
	rt.Calls.Pause = func(int) {}
	rt.Calls.Ps = func() string { return "" }
	rt.Calls.Kill = func(float64, string) {}
	s.herdrRT = rt
	n := len(asked())
	for _, c := range []struct {
		setup herdr.MigrationSetup
		want  bool
	}{
		{nil, false},
		{g143Setup{}, false},
		{g143Setup{bin: "/opt/herdr-core"}, true},
		{g143Setup{bin: "/opt/herdr-core", err: "failed to start"}, false},
	} {
		rt.Setup = c.setup
		if got, ok := s.herdrGoAvailable(ctx); !ok || got != c.want {
			t.Errorf("setup %v: %v %v", c.setup, got, ok)
		}
		if h.HerdrAvailable(ctx) != c.want {
			t.Errorf("host, setup %v", c.setup)
		}
	}
	// Offline: no chats.
	if c, err := h.HerdrChats(ctx); err != nil || jsonx.MarshalString(c) != `[]` {
		t.Fatal(c, err)
	}
	if len(asked()) != n {
		t.Fatal("asked Node:", asked()[n:])
	}

	// Online: available even after a failed core start, and its chats.
	rt.Watches.Watch(g143Obj(t, `{"paneId":"w1:p1","threadId":"main","task":"\n fix the login bug\nand test it","workspace":"Old","agent":"claude"}`))
	rt.Watches.Watch(g143Obj(t, `{"paneId":"w1:p9","threadId":"main","task":"gone"}`))
	rt.Start()
	t.Cleanup(rt.Stop)
	var chats []any
	for d := time.Now().Add(10 * time.Second); time.Now().Before(d); time.Sleep(10 * time.Millisecond) {
		if chats, _ = h.HerdrChats(ctx); len(chats) > 0 {
			break
		}
	}
	if got := jsonx.MarshalString(chats); got != `[{"paneId":"w1:p1","workspace":"Alma","agent":"claude","title":"Fix login","task":"fix the login bug","status":"working","cwd":"/w1","startedAt":"1970-01-01T00:00:01.000Z","activeAt":"1970-01-01T00:00:01.000Z"}]` {
		t.Fatal(got)
	}
	if !h.HerdrAvailable(ctx) {
		t.Fatal("online, not available")
	}
	// G144: what Node's readers are told.
	if got := g144State(t, s); got != `{"available":true,"working":1}` {
		t.Fatal(got)
	}
	// Settings → General → Use Herdr off.
	setting := func(v string) {
		mustExec(t, db, `INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, v)
	}
	setting(`{"general":{"herdrEnabled":false}}`)
	if h.HerdrAvailable(ctx) {
		t.Fatal("available with Use Herdr off")
	}
	if got := g144State(t, s); got != `{"available":false,"working":1}` {
		t.Fatal(got)
	}
	// Settings → Coding Agent set to Built-in: herdr is there, but coding
	// is done here (and the herdr skill is not offered).
	setting(`{"general":{"herdrEnabled":true},"chat":{"coderAgentProviderId":"__builtin__"}}`)
	if a, _ := s.herdrGoAvailable(ctx); !a {
		t.Fatal("herdr not available")
	}
	if h.HerdrAvailable(ctx) {
		t.Fatal("coding to herdr with the built-in coder chosen")
	}
	setting(`{"chat":{"coderAgentProviderId":"claude-code"}}`)
	if !h.HerdrAvailable(ctx) {
		t.Fatal("not coding to herdr")
	}
	// Settings → Skills: the herdr skill turned off.
	home, bundled := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(bundled, "herdr"), 0o755)
	os.WriteFile(filepath.Join(bundled, "herdr", "SKILL.md"), []byte("---\nname: Herdr\ndescription: coding agents in herdr\n---\nUse herdr.\n"), 0o644)
	mustExec(t, db, `CREATE TABLE skills (id TEXT PRIMARY KEY, path TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, sort_order INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL)`)
	newSkills := func() *skills.Service {
		return &skills.Service{DB: s.DB, Bridge: g143Skills{bundled}, Home: func() (string, error) { return home, nil }}
	}
	s.Skills = newSkills()
	all, _, err := s.Skills.Cache(ctx)
	if err != nil || len(all) != 1 || all[0].Val("enabled") != true {
		t.Fatal(all, err)
	}
	if !h.HerdrAvailable(ctx) {
		t.Fatal("not coding to herdr with the skill on")
	}
	mustExec(t, db, `INSERT INTO skills (id, path, enabled, sort_order, updated_at) VALUES (?, ?, 0, 0, ?)`, all[0].Val("id"), all[0].Val("path"), crTS)
	s.Skills = newSkills()
	if h.HerdrAvailable(ctx) {
		t.Fatal("coding to herdr with its skill off")
	}
	if a, _ := s.herdrGoAvailable(ctx); !a {
		t.Fatal("herdr not available")
	}
	if len(asked()) != n {
		t.Fatal("asked Node:", asked()[n:])
	}
}

// index.ts's readers, as ported.
func TestG143HerdrReadsNodeSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "herdr", "index.ts"))
	if err != nil {
		t.Skip(err)
	}
	for _, want := range []string{
		"    if (!service.herdrWanted()) return false;\n    if (service.hub.isOnline()) return true;\n    // A core that failed to start last time: the work is done here instead.\n    return !!service.setup?.binary() && !service.setup.state().error;",
		"return service?.followed() ?? [];",
		"return followedChats(this.watches.all(), this.hub.currentSnapshot(), this.hub.isOnline());",
	} {
		if !strings.Contains(string(src), want) {
			t.Fatalf("index.ts lost %q", want)
		}
	}
	for file, wants := range map[string][]string{
		"personal/policy.ts": {"return !herdrSkillOff() && !builtinCoderChosen() && herdrAnswers();"},
		"server.ts": {"codingGoesToHerdr(\n                    herdrAvailable,\n                    () => skillsManager.isTurnedOff('herdr'),\n                    () => builtinCoderChosen(this.coderAgentSelection())",
			"process.env.ALMA_GO_HERDR === '1' && GO_PLUGIN_SET_URL ? () => goBridgePost(GO_PLUGIN_SET_URL, '" + herdrStatePath + "', {}) : null"},
		"herdr/index.ts":          {"if (!service) return goHerdrState()?.available ?? false;", "if (!service) return goHerdrState()?.working ?? 0;"},
		"skills/skillsManager.ts": {"return !!skill && !skill.enabled;", "return Array.from(this.skills.values()).find(s => s.name.toLowerCase() === normalizedName);"},
	} {
		src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", file))
		if err != nil {
			t.Skip(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(src), want) {
				t.Fatalf("%s lost %q", file, want)
			}
		}
	}
}
