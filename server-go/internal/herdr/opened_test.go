package herdr

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// pseudoyu's report: `alma herdr new --cwd '~/Developer/alma'` on a machine
// whose only workspace was ~ opened the chat in ~. The ~ expands to this
// machine's home, a home workspace does not hold every folder under it, and
// the workspace it opens is remembered for `alma herdr close`.
func TestTaskTildeCwdOpensItsOwnWorkspace(t *testing.T) {
	old := lookupHome
	defer func() { lookupHome = old }()
	lookupHome = func() (string, bool) { return "/u", true }
	f := newHub()
	v, _ := jsonx.Parse([]byte(`{"workspaces":[{"workspace_id":"wh","label":"~"}],
		"tabs":[{"tab_id":"t1","workspace_id":"wh","number":1}],
		"panes":[{"pane_id":"p1","tab_id":"t1","workspace_id":"wh","agent":"claude","agent_status":"idle","cwd":"/u"}]}`))
	f.snap = v
	var created string
	f.calls["workspace.create"] = func(p *jsonx.Object) (any, *jsonx.Object) {
		created = js(p)
		return map[string]any{"workspace": map[string]any{"workspace_id": "w7"}, "root_pane": map[string]any{"pane_id": "w7:p1"}}, nil
	}
	for _, m := range []string{"agent.start", "agent.prompt", "tab.rename"} {
		f.calls[m] = func(*jsonx.Object) (any, *jsonx.Object) { return map[string]any{}, nil }
	}
	reg, s := hubReg(f)
	s.DataDir = t.TempDir()
	got := routetest.Obj(t, reg, "POST", "/api/herdr/task", `{"cwd":"~/Developer/alma","text":"go"}`, 200)
	if created != `{"label":"alma","cwd":"/u/Developer/alma","focus":false}` {
		t.Fatalf("workspace.create %s (%s)", created, js(got))
	}
	if ids := s.readOpened(); js(ids) != `["w7"]` {
		t.Fatalf("opened %s", js(ids))
	}
	// Continuing a chat in a workspace the user had is never remembered.
	routetest.Obj(t, reg, "POST", "/api/herdr/task", `{"pane":"p1","text":"go"}`, 200)
	if ids := s.readOpened(); js(ids) != `["w7"]` {
		t.Fatalf("opened %s", js(ids))
	}
	if strings.Contains(f.ops(), "workspace.close") {
		t.Fatal(f.ops())
	}
}

func TestMarkOpenedKeepsTheNewest(t *testing.T) {
	s := &Service{DataDir: t.TempDir()}
	for _, id := range []string{"a", "b", "a"} {
		s.markOpened(id)
	}
	if js(s.readOpened()) != `["b","a"]` {
		t.Fatal(js(s.readOpened()))
	}
	(&Service{}).markOpened("x") // no DataDir: nothing, no panic
}
