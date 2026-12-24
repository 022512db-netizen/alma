package herdr

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// Archiving the coordinator archives its workers' chats, each in a tab of
// its own; a pane sharing a tab, a shell and the coordinator's own tab are
// left alone.
func TestArchiveTakesTheCrewAlong(t *testing.T) {
	defer func(h func(string) string, d time.Duration) { hostDir, crewGone = h, d }(hostDir, crewGone)
	hostDir = func(string) string { return "" }
	crewGone = 10 * time.Millisecond
	dir, home := t.TempDir(), t.TempDir()
	pane := func(id, tab, agent, session string) string {
		s := `{"pane_id":"` + id + `","tab_id":"` + tab + `","workspace_id":"w1","agent":` + agent + `,"cwd":"/code"`
		if session != "" {
			s += `,"agent_session":{"agent":` + agent + `,"kind":"id","value":"` + session + `"}`
		}
		return s + `}`
	}
	snap := jobj(t, `{"workspaces":[{"workspace_id":"w1","label":"app"}],
		"tabs":[{"tab_id":"t1","workspace_id":"w1"},{"tab_id":"t2","workspace_id":"w1"},{"tab_id":"t3","workspace_id":"w1"},{"tab_id":"t4","workspace_id":"w1"},{"tab_id":"t5","workspace_id":"w1"}],
		"panes":[`+strings.Join([]string{
		pane("p1", "t1", `"claude"`, "lead"),
		pane("p1b", "t1", `"claude"`, "same-tab"),
		pane("p2", "t2", `"claude"`, "worker-a"),
		pane("p3", "t3", `null`, ""),
		pane("p4", "t4", `"codex"`, "worker-b"),
		pane("p5", "t5", `"codex"`, "shares"),
		pane("p5b", "t5", `null`, ""),
	}, ",")+`]}`)
	clock, timers := newFakeClock(), &runtimeTimers{}
	b := &archiveBackend{fakeBackend: snapsClient(snap), answer: func(m string) (any, error) {
		if m == "pane.process_info" {
			return nil, errors.New("no such process")
		}
		return obj(), nil
	}}
	r := NewRuntime(RuntimeOptions{
		DataDir: dir, Old: b, NoCore: true,
		Hub: HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now: func() float64 { return 1_800_000_000_000 }, After: timers.after, Every: timers.everyMs,
		Getenv: func(string) string { return "" }, Home: home, Lsof: noLsof, ClaudeProcesses: noClaudes,
		ClaudeDirs: func() []string { return nil }, CodexHomes: func() []string { return nil },
		Finders: func(o SessionNamersOptions) SessionNamersOptions { return o },
	})
	r.Start()
	defer r.Stop()
	clock.Advance(2 * time.Second)
	r.Listener.Wait()
	b.calls()

	var asked []string
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r, Crew: func(p string) []string {
		asked = append(asked, p)
		return []string{"p1b", "p2", "p3", "gone", "p4", "p5"}
	}}
	reg := router.New("")
	s.Register(reg)
	// One that can't be archived ends no swarm.
	routetest.Obj(t, reg, "POST", "/api/herdr/archive", `{"pane":"p3"}`, 200)
	if len(asked) != 0 {
		t.Fatalf("asked for the crew of %q", asked)
	}
	routetest.Obj(t, reg, "POST", "/api/herdr/archive", `{"pane":"p1"}`, 200)
	r.crews.Wait()
	var got string
	for _, c := range r.Archive.List() {
		got += c.Val("session").(string) + " "
	}
	if n := len(r.Archive.List()); n != 3 || !strings.Contains(got, "lead") || !strings.Contains(got, "worker-a") || !strings.Contains(got, "worker-b") {
		t.Fatalf("archived %d: %s", n, got)
	}
	if len(asked) != 1 || asked[0] != "p1" {
		t.Fatalf("crew asked for %q", asked)
	}
	closed := b.calls()
	for _, tab := range []string{"t1", "t2", "t4"} {
		if !strings.Contains(closed, `"`+tab+`"`) {
			t.Errorf("tab %s is still open: %s", tab, closed)
		}
	}
	for _, tab := range []string{"t3", "t5"} {
		if strings.Contains(closed, `"`+tab+`"`) {
			t.Errorf("tab %s was closed: %s", tab, closed)
		}
	}
}
