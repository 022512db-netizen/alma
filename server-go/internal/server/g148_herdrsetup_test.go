package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// G148: the runtime gets its agent setup where Herdr Core can be, never
// in a session (no Herdr Core setup there).
func TestG148HerdrAgentSetup(t *testing.T) {
	old := herdrAgentInstaller
	herdrAgentInstaller = func(context.Context, herdr.InstallerSpec, func(herdr.InstallerProgress)) (string, error) {
		t.Fatal("installer ran")
		return "", nil
	}
	t.Cleanup(func() { herdrAgentInstaller = old })
	rt := herdr.NewRuntime(herdr.RuntimeOptions{
		DataDir:         filepath.Join(t.TempDir(), "herdr"),
		Old:             &g136Old{},
		NoCore:          true,
		Hub:             herdr.HerdrHubOptions{Present: func(string) bool { return false }},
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
	s := &Server{}
	s.herdrAgentSetup(rt)
	if rt.AgentSetup != nil {
		t.Fatal("agent setup without Herdr Core's")
	}
	rt.Setup = g143Setup{}
	s.herdrAgentSetup(rt)
	setup := rt.AgentSetup
	if setup == nil || len(setup.Installable()) == 0 || setup.Recipe(herdr.DefaultAgent) == nil {
		t.Fatal("no agent setup")
	}
	s.herdrAgentSetup(rt)
	if rt.AgentSetup != setup {
		t.Fatal("made again")
	}
	if st := rt.SetupState(); st.Val("installable") == nil {
		t.Fatal(st)
	}
	src, err := os.ReadFile("g136_herdrgo.go")
	if err != nil || !strings.Contains(string(src), "rt := herdr.NewRuntime(o)\n\ts.herdrAgentSetup(rt)") {
		t.Fatal("not wired", err)
	}
}

// index.ts's agentSetup, as wired.
func TestG148HerdrAgentSetupNodeSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "herdr", "index.ts"))
	if err != nil {
		t.Skip(err)
	}
	for _, want := range []string{
		"env: coreEnv(process.env),",
		"installed: () => {\n                      forgetInstalledAgents();\n                      return installedAgentKinds();",
		"onInstalled: () => forgetInstalledAgents(),",
		"onChange: () => this.hub.announce(),",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("index.ts lost %q", want)
		}
	}
}
