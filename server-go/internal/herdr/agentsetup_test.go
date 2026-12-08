package herdr

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Ported from electron/herdr/agent-setup.test.ts.

type agentFake struct {
	mu        sync.Mutex
	answers   [][]string
	specs     []InstallerSpec
	installed []string
}

func newAgentSetup(goos string, installed [][]string, installer Installer) (*AgentSetup, *agentFake) {
	f := &agentFake{answers: installed}
	if installer == nil {
		installer = func(context.Context, InstallerSpec, func(InstallerProgress)) (string, error) { return "", nil }
	}
	if goos == "" {
		goos = "darwin"
	}
	s := NewAgentSetup(AgentSetupOptions{
		GOOS: goos, Arch: "arm64", Home: "/Users/u", Env: []string{},
		Installer: func(ctx context.Context, spec InstallerSpec, p func(InstallerProgress)) (string, error) {
			f.mu.Lock()
			f.specs = append(f.specs, spec)
			f.mu.Unlock()
			return installer(ctx, spec, p)
		},
		Installed: func(context.Context) []string {
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.answers) > 1 {
				a := f.answers[0]
				f.answers = f.answers[1:]
				return a
			}
			if len(f.answers) == 1 {
				return f.answers[0]
			}
			return nil
		},
		OnInstalled: func(kind string) {
			f.mu.Lock()
			f.installed = append(f.installed, kind)
			f.mu.Unlock()
		},
	})
	return s, f
}

func TestAgentSetupInstallable(t *testing.T) {
	if got := InstallableKinds("darwin"); !reflect.DeepEqual(got, []string{"claude", "codex", "opencode", "amp", "agy"}) {
		t.Errorf("darwin = %q", got)
	}
	if got := InstallableKinds("windows"); !reflect.DeepEqual(got, []string{"claude", "codex"}) {
		t.Errorf("windows = %q", got)
	}
}

// The vendor's installer runs, then the agent is found.
func TestAgentSetupInstalls(t *testing.T) {
	s, f := newAgentSetup("", [][]string{{}, {"claude"}}, nil)
	if ok, err := s.Install("claude"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	sp := f.specs[0]
	if sp.Name != "Claude Code" || sp.Script != "https://claude.ai/install.sh" || sp.Shell != "bash" || !reflect.DeepEqual(sp.Watch, []string{"/Users/u/.claude/downloads"}) || sp.Size == nil {
		t.Errorf("spec = %+v", sp)
	}
	if got := s.States(); !reflect.DeepEqual(got, []AgentInstallState{{Kind: "claude", Name: "Claude Code", Phase: "installed"}}) {
		t.Errorf("states = %+v", got)
	}
	if !reflect.DeepEqual(f.installed, []string{"claude"}) {
		t.Errorf("onInstalled = %q", f.installed)
	}
}

func TestAgentSetupWindows(t *testing.T) {
	s, f := newAgentSetup("windows", [][]string{{}, {"codex"}}, nil)
	if ok, _ := s.Install("codex"); !ok {
		t.Fatal("not installed")
	}
	if sp := f.specs[0]; sp.Script != "https://chatgpt.com/codex/install.ps1" || sp.Shell != "ps1" {
		t.Errorf("spec = %+v", sp)
	}
}

func TestAgentSetupAlreadyThere(t *testing.T) {
	s, f := newAgentSetup("", [][]string{{"claude"}}, nil)
	if ok, _ := s.Install("claude"); !ok {
		t.Fatal("not installed")
	}
	if len(f.specs) != 0 {
		t.Error("installer ran")
	}
	if p := s.States()[0].Phase; p != "installed" {
		t.Errorf("phase = %s", p)
	}
	if len(f.installed) != 0 {
		t.Error("onInstalled for one already there")
	}
}

func TestAgentSetupProgress(t *testing.T) {
	release := make(chan struct{})
	s, _ := newAgentSetup("", [][]string{{}, {"codex"}}, func(_ context.Context, _ InstallerSpec, p func(InstallerProgress)) (string, error) {
		q := 0.25
		p(InstallerProgress{Step: "download", Progress: &q})
		<-release
		return "", nil
	})
	a := make(chan bool)
	go func() { ok, _ := s.Install("codex"); a <- ok }()
	waitFor(t, "progress", func() bool {
		st := s.States()
		return len(st) == 1 && st[0].Phase == "installing" && st[0].Step == "download" && st[0].Progress != nil && *st[0].Progress == 0.25
	})
	if !s.Busy() {
		t.Error("not busy")
	}
	// One at a time: a second call waits for the first.
	b := make(chan bool)
	go func() { ok, _ := s.Install("codex"); b <- ok }()
	time.Sleep(100 * time.Millisecond)
	close(release)
	if !<-a || !<-b {
		t.Error("not installed")
	}
	if s.Busy() {
		t.Error("still busy")
	}
}

func TestAgentSetupFailure(t *testing.T) {
	s, _ := newAgentSetup("", [][]string{{}}, func(context.Context, InstallerSpec, func(InstallerProgress)) (string, error) {
		return "", &InstallError{Message: "Failed to get a valid version from downloads.claude.ai", Code: "region", Log: "line 1\nline 2"}
	})
	if ok, _ := s.Install("claude"); ok {
		t.Fatal("installed")
	}
	want := []AgentInstallState{{Kind: "claude", Name: "Claude Code", Phase: "failed", Error: "Failed to get a valid version from downloads.claude.ai", Code: "region", Log: "line 1\nline 2"}}
	if got := s.States(); !reflect.DeepEqual(got, want) {
		t.Errorf("states = %+v", got)
	}
	s.Dismiss("claude")
	if got := s.States(); len(got) != 0 {
		t.Errorf("states = %+v", got)
	}

	// A plain error is a failed one.
	s, _ = newAgentSetup("", [][]string{{}}, func(context.Context, InstallerSpec, func(InstallerProgress)) (string, error) {
		return "", errors.New("boom")
	})
	if ok, _ := s.Install("codex"); ok {
		t.Fatal("installed")
	}
	if got := s.States()[0]; got.Code != "failed" || got.Error != "boom" || got.Log != "" {
		t.Errorf("state = %+v", got)
	}
}

// A terminal that still can't find the agent after its installer.
func TestAgentSetupNotFoundAfter(t *testing.T) {
	s, _ := newAgentSetup("", [][]string{{"codex"}, {"codex"}}, nil)
	if ok, _ := s.Install("claude"); ok {
		t.Fatal("installed")
	}
	if got := s.States()[0]; got.Phase != "failed" || got.Code != "failed" {
		t.Errorf("state = %+v", got)
	}
	// A look that can't tell (nil) trusts the installer.
	s, _ = newAgentSetup("", nil, nil)
	if ok, _ := s.Install("claude"); !ok {
		t.Fatal("not installed")
	}
}

func TestAgentSetupQueue(t *testing.T) {
	s, _ := newAgentSetup("", nil, nil)
	s.Queue([]string{"claude", "nope", "codex"})
	var got [][2]string
	for _, j := range s.States() {
		got = append(got, [2]string{j.Kind, j.Phase})
	}
	if !reflect.DeepEqual(got, [][2]string{{"claude", "queued"}, {"codex", "queued"}}) {
		t.Errorf("queued = %q", got)
	}
	if !s.Busy() {
		t.Error("not busy")
	}
	s.Unqueue()
	if len(s.States()) != 0 {
		t.Errorf("states = %+v", s.States())
	}
	// An install goes to the end of the list.
	s.Queue([]string{"claude", "codex"})
	if ok, _ := s.Install("claude"); !ok {
		t.Fatal("not installed")
	}
	if st := s.States(); st[0].Kind != "codex" || st[1].Kind != "claude" {
		t.Errorf("order = %+v", st)
	}
}

func TestAgentSetupRefuses(t *testing.T) {
	s, _ := newAgentSetup("windows", nil, nil)
	_, err := s.Install("amp")
	if ie := installErr(t, err); !strings.Contains(ie.Message, "can't install") || ie.Code != "unsupported" {
		t.Errorf("err = %+v", ie)
	}
}

// Claude Code's size comes from its release manifest (a local server).
func TestClaudeSize(t *testing.T) {
	version := "2.1.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			w.Write([]byte(version + "\n"))
		case "/2.1.0/manifest.json":
			w.Write([]byte(`{"platforms":{"darwin-arm64":{"size":123456},"linux-x64":{"size":0}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := claudeReleases
	claudeReleases = srv.URL
	defer func() { claudeReleases = old }()
	ctx := context.Background()
	if n, ok := claudeSize(ctx, "darwin", "arm64"); !ok || n != 123456 {
		t.Errorf("darwin = %d %v", n, ok)
	}
	if _, ok := claudeSize(ctx, "linux", "x64"); ok {
		t.Error("a zero size was used")
	}
	if _, ok := claudeSize(ctx, "windows", "x64"); ok {
		t.Error("windows sized")
	}
	version = "garbage"
	if _, ok := claudeSize(ctx, "darwin", "arm64"); ok {
		t.Error("a bad version was used")
	}
}

// TestAgentSetupMirrorsNode: the parts of agent-setup.ts this port follows.
func TestAgentSetupMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "agent-setup.ts")
	for _, want := range []string{
		"const CLAUDE_RELEASES = 'https://downloads.claude.ai/claude-code-releases';",
		"sh: { url: 'https://claude.ai/install.sh', shell: 'bash' },",
		"ps1: 'https://claude.ai/install.ps1',",
		"watch: home => [path.join(home, '.claude', 'downloads')],",
		"sh: { url: 'https://chatgpt.com/codex/install.sh', shell: 'sh' },",
		"ps1: 'https://chatgpt.com/codex/install.ps1',",
		"{ kind: 'opencode', name: 'OpenCode', sh: { url: 'https://opencode.ai/install', shell: 'bash' } },",
		"{ kind: 'amp', name: 'Amp', sh: { url: 'https://ampcode.com/install.sh', shell: 'bash' } },",
		"{ kind: 'agy', name: 'Antigravity', sh: { url: 'https://antigravity.google/cli/install.sh', shell: 'bash' } },",
		"export const DEFAULT_AGENT = 'claude';",
		"const key = `${platform}-${arch === 'arm64' ? 'arm64' : 'x64'}`;",
		"throw new InstallError(`${r.name} was installed, but a terminal on this computer can't find it yet`, 'failed', '');",
		"if (!r) return Promise.reject(new InstallError(`Alma can't install \"${kind}\" on this computer`, 'unsupported', ''));",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("agent-setup.ts changed: %q gone", want)
		}
	}
}
