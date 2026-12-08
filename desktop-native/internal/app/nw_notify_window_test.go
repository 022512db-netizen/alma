package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// With project A in the first window and B in a New Window, a
// notification about a chat of A opened in the B window that raised it
// (Discord: jym). It opens in the window on that chat, else on its
// project, else one listing every project, else where it was raised.
func TestNotificationOpensInItsProjectsWindow(t *testing.T) {
	ws := func(id string) *string { return &id }
	mk := func(scope string) *App {
		w := New()
		w.sb.workspaces = []api.Workspace{{ID: "wsA", Name: "A"}, {ID: "wsB", Name: "B"}}
		w.threads = []api.Thread{
			{ID: "tA", WorkspaceID: ws("wsA")},
			{ID: "tB", WorkspaceID: ws("wsB")},
			{ID: "tNone"},
		}
		w.nw.scope = &nwScope{project: scope}
		return w
	}
	root, kid := mk("wsA"), mk("wsB")
	kid.nw.parent = root
	root.nw.kids = map[*App]bool{kid: true}
	root.current, kid.current = "x", "y"

	cases := []struct {
		name   string
		from   *App
		thread string
		want   *App
	}{
		{"A's chat raised in B's window", kid, "tA", root},
		{"B's chat raised in A's window", root, "tB", kid},
		{"own project", kid, "tB", kid},
		{"in no project", kid, "tNone", kid},
	}
	for _, c := range cases {
		if got := c.from.nwWindowFor(c.thread); got != c.want {
			t.Errorf("%s: opened in the wrong window", c.name)
		}
	}

	kid.current = "tA"
	if kid.nwWindowFor("tA") != kid || root.nwWindowFor("tA") != kid {
		t.Errorf("the window already on the chat was passed over")
	}
	kid.current = "y"

	kid.nw.scope.project = "" // every project
	root.nw.scope.project = "wsB"
	if root.nwWindowFor("tA") != kid {
		t.Errorf("A's chat did not go to the window listing every project")
	}
	if kid.nwWindowFor("tB") != root {
		t.Errorf("B's chat did not go to the window keeping to B")
	}
}
