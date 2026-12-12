package herdr

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Discord (xiaoyumuxi): a fresh Windows install showed "herdr isn't
// running" with Retry and no way to set Herdr Core up. The Go runtime
// never gave its hub the setup state (index.ts hub.setSetup), so the
// offline herdr message had no setup and the desktop's Set up card never
// showed.
func TestRuntimeHerdrMessageCarriesSetup(t *testing.T) {
	home := t.TempDir()
	r := NewRuntime(RuntimeOptions{
		DataDir:         t.TempDir(),
		Old:             snapsClient(jobj(t, `{"workspaces":[],"panes":[]}`)),
		NoCore:          true,
		Setup:           NewCoreSetup(CoreSetupOptions{GOOS: "windows", Arch: "x64", Home: home, Env: []string{}, Exists: func(string) bool { return false }, Now: time.Now}),
		Hub:             HerdrHubOptions{Home: home, Clock: newFakeClock()},
		Now:             func() float64 { return 1_800_000_000_000 },
		After:           (&runtimeTimers{}).after,
		Every:           (&runtimeTimers{}).everyMs,
		Getenv:          func(string) string { return "" },
		Home:            home,
		Lsof:            noLsof,
		ClaudeProcesses: noClaudes,
		ClaudeDirs:      func() []string { return nil },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
	})
	r.Hub.mu.Lock()
	msg := r.Hub.herdrMessage()
	r.Hub.mu.Unlock()
	if msg.Val("online") != false {
		t.Fatalf("online = %v, want false before any poll", msg.Val("online"))
	}
	setup, ok := msg.Val("setup").(*jsonx.Object)
	if !ok {
		t.Fatalf("herdr message has no setup: %v", msg)
	}
	if got := setup.Val("phase"); got != "missing" {
		t.Fatalf("setup phase = %v, want missing", got)
	}
}
