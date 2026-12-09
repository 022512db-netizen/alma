package herdr

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G148: the setup routes on a runtime whose herdr is offline. No shell,
// installer or Herdr Core runs: the installer and the agents found are
// fakes.
func TestG148SetupRoutes(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             snapsClient(jobj(t, `{"panes":[]}`)),
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(string) bool { return false }, Home: home},
		Getenv:          func(string) string { return "" },
		Home:            home,
		Lsof:            noLsof,
		ClaudeProcesses: noClaudes,
		ClaudeDirs:      func() []string { return nil },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
	})
	var pauses int
	r.Calls.Pause = func(int) { pauses++ }
	r.Calls.Ps = func() string { return "" }
	r.Calls.Kill = func(float64, string) {}
	reg := router.New("")
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r}
	s.Register(reg)

	// Without Herdr Core (a session, or a computer it doesn't run on).
	notHere := `{"error":{"code":"unsupported","message":"not available in this session"}}`
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/setup/onboard", `{}`, 400), notHere)
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/install", `{"kind":"claude"}`, 400), notHere)
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/dismiss", `{"kind":"claude"}`, 400), notHere)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/migrate", "", 200), js(r.Migration.Message()))
	if got := js(r.Migration.Message()); !strings.Contains(got, `"core":"unsupported"`) {
		t.Fatal(got)
	}
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/migrate", "", 400), `{"error":{"code":"unsupported","message":"Herdr Core is not available here"}}`)

	// With Herdr Core's setup, as the server gives it.
	var mu sync.Mutex
	found := map[string]bool{}
	var specs []string
	r.Setup = &fakeMigSetup{ok: true, state: SetupState{Phase: "missing"}}
	r.Migration = r.newMigration()
	r.Installed = NewInstalledAgents(InstalledAgentsOptions{
		GOOS:    "darwin",
		Home:    home,
		Getenv:  func(string) string { return "" },
		Environ: func() []string { return nil },
		OnPath: func() map[string]bool {
			mu.Lock()
			defer mu.Unlock()
			out := map[string]bool{}
			for k := range found {
				out[k] = true
			}
			return out
		},
		Run: func(context.Context, string, []string, string, []string) string { return "" },
		Now: time.Now,
	})
	r.AgentSetup = NewAgentSetup(AgentSetupOptions{
		GOOS: "darwin", Arch: "arm64", Home: home, Env: []string{},
		Installer: func(_ context.Context, spec InstallerSpec, _ func(InstallerProgress)) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			specs = append(specs, spec.Name)
			for _, k := range InstallableKinds("darwin") {
				if rc := r.AgentSetup.Recipe(k); rc != nil && rc.Name == spec.Name {
					found[k] = true
				}
			}
			return "", nil
		},
		Installed: func(context.Context) []string {
			r.Installed.Forget()
			return r.Installed.Kinds()
		},
		OnInstalled: func(string) { r.Installed.Forget() },
		OnChange:    r.Hub.Announce,
	})

	// Offline: no move into Herdr Core.
	why, _ := r.Hub.WhyOffline()
	if why == "" {
		why = "herdr is not running"
	}
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/migrate", "", 502), `{"error":{"code":"herdr_unavailable","message":`+js(why)+`}}`)

	// A first setup on a computer with no agent: Herdr Core installed and
	// Claude Code beside it. Herdr Core never answers here, so 502 after
	// fifteen seconds of looking.
	installable := `"installable":["claude","codex","opencode","amp","agy"]`
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/setup/onboard", "", 502),
		`{"online":false,"phase":"missing","agents":[{"kind":"claude","name":"Claude Code","phase":"installed"}],`+installable+`}`)
	if got := r.Setup.(*fakeMigSetup).installs; got != 1 || pauses != 30 || strings.Join(specs, ",") != "Claude Code" {
		t.Fatalf("installs %d pauses %d specs %v", got, pauses, specs)
	}
	// Asked for: only what isn't there and Alma can install.
	codex := r.AgentSetup.Recipe("codex").Name
	routetest.Obj(t, reg, "POST", "/api/herdr/setup/onboard", `{"agents":["claude","codex","nope",3]}`, 502)
	if strings.Join(specs, ",") != "Claude Code,"+codex {
		t.Fatal(specs)
	}
	// None asked for, an agent there: no agent installed.
	routetest.Obj(t, reg, "POST", "/api/herdr/setup/onboard", `{"agents":"claude"}`, 502)
	if len(specs) != 2 {
		t.Fatal(specs)
	}

	// One agent.
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/install", `{"kind":"bogus"}`, 400), `{"error":{"code":"unsupported","message":"Alma can't install \"bogus\" on this computer"}}`)
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/install", `{}`, 400), `{"error":{"code":"unsupported","message":"Alma can't install \"\" on this computer"}}`)
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/install", `{"kind":null}`, 400), `{"error":{"code":"unsupported","message":"Alma can't install \"\" on this computer"}}`)
	got := routetest.Obj(t, reg, "POST", "/api/herdr/agents/install", `{"kind":"opencode"}`, 200)
	opencode := r.AgentSetup.Recipe("opencode").Name
	wantJSON(t, got, `{"ok":true,"agent":{"kind":"opencode","name":`+js(opencode)+`,"phase":"installed"}}`)
	// Taken off the list.
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/dismiss", `{"kind":"opencode"}`, 200), `{"ok":true}`)
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/agents/dismiss", `{"kind":"nope"}`, 200), `{"ok":true}`)
	for _, st := range r.AgentSetup.States() {
		if st.Kind == "opencode" {
			t.Fatal("still listed")
		}
	}
	// The setup state the phone reads lists the agents.
	if st := js(r.SetupState()); !strings.Contains(st, `"agents":[{"kind":"claude"`) || !strings.Contains(st, installable) {
		t.Fatal(st)
	}
}

// Onboard runs once at a time: a second call waits for the first.
func TestG148OnboardOnce(t *testing.T) {
	r := &Runtime{Hub: nil}
	c := &setupCall{done: make(chan struct{})}
	r.onboarding = c
	got := make(chan bool)
	go func() { got <- r.Onboard(nil, false) }()
	select {
	case <-got:
		t.Fatal("did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	c.ok = true
	close(c.done)
	if !<-got {
		t.Fatal("not the first one's answer")
	}
}

// Begin answers once the move has begun: its first state is set.
func TestG148MigrationBegin(t *testing.T) {
	r, c := newMigRig(t)
	o := r.options(c, &fakeMigSetup{}, "")
	inner := o.Deps
	release := make(chan struct{})
	var once sync.Once
	o.Deps = func() AgentDeps {
		d := inner()
		call := d.Call
		d.Call = func(method string, params any, to time.Duration) (any, error) {
			once.Do(func() { <-release })
			return call(method, params, to)
		}
		return d
	}
	m := NewMigration(o)
	errs := make(chan error, 2)
	m.Begin(func(err error) { errs <- err })
	if got := js(m.Message()); !strings.Contains(got, `"state":{"running":true,"total":1,"done":0,`) || !m.Auto() {
		t.Fatalf("begun: %s", got)
	}
	// Asked again while it runs: nothing new.
	m.Begin(func(err error) { errs <- err })
	close(release)
	for d := time.Now().Add(10 * time.Second); m.Running(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(d) {
			t.Fatal("still running")
		}
	}
	if got := js(m.Message()); !strings.Contains(got, `"running":false`) {
		t.Fatal(got)
	}
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}

	// A move that fails is heard.
	m = NewMigration(r.options(c, nil, ""))
	m.Begin(func(err error) { errs <- err })
	select {
	case err := <-errs:
		var re *RPCError
		if !errors.As(err, &re) || re.Code != "unsupported" {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no error")
	}
}

func TestG148SetupRoutesNodeSource(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, line := range []string{
		"if (!svc.setup || !svc.agentSetup) return res.status(400).json({ error: { code: 'unsupported', message: 'not available in this session' } });",
		"const agents = Array.isArray(raw) ? raw.filter((k): k is string => typeof k === 'string') : undefined;",
		"res.status(ok ? 200 : 502).json({ online: svc.hub.isOnline(), ...svc.setupState() });",
		"const kind = String((req.body as { kind?: unknown } | undefined)?.kind ?? '');",
		"if (!svc.agentSetup.recipe(kind)) return res.status(400).json({ error: { code: 'unsupported', message: `Alma can't install \"${kind}\" on this computer` } });",
		"res.status(ok ? 200 : 502).json({ ok, agent: state });",
		"svc.agentSetup.dismiss(String((req.body as { kind?: unknown } | undefined)?.kind ?? ''));",
		"if (svc.coreStatus() === 'unsupported') return res.status(400).json({ error: { code: 'unsupported', message: 'Herdr Core is not available here' } });",
		"if (!svc.hub.isOnline()) return res.status(502).json({ error: { code: 'herdr_unavailable', message: svc.hub.whyOffline() || 'herdr is not running' } });",
		"const asked = agents ?? (have?.length ? [] : [DEFAULT_AGENT]);",
		"const wanted = asked.filter(k => !have?.includes(k) && !!this.agentSetup?.recipe(k));",
		"return this.setup.binary() ? this.ensureOnline() : (await this.setup.install()) && (await this.waitOnline());",
		"for (const kind of wanted) ok = (await this.agentSetup!.install(kind)) && ok;",
		"this.migration = begin;\n            this.announceMigrate();",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("index.ts no longer has %q", line)
		}
	}
}
