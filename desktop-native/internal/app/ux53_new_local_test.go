package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ⌘⇧N from a worktree's chat opens a new chat in the worktree's project,
// with Worktree off.
func TestUx53NewLocal(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, _ := liveApp()
	sp := func(s string) *string { return &s }
	a.sb.workspaces = []api.Workspace{{ID: "p1"}, {ID: "w1", IsWorktree: true, ParentWorkspaceID: sp("p1")}}
	a.threads[0].WorkspaceID = sp("w1")
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyN)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if a.current != "" {
		t.Fatalf("still on %q", a.current)
	}
	sel := a.cmpWsSelection("")
	if sel.id != "p1" || sel.tree == nil || *sel.tree {
		t.Fatalf("selection %+v tree %v", sel, sel.tree)
	}
}

// Plain New Chat in project mode starts in the open chat's project (a
// worktree's chat: its project); in simple mode it does not.
func TestNewChatProjectModeTakesOpenProject(t *testing.T) {
	for _, mode := range []string{"project", "simple"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
			t.Setenv("ALMA_DATA_DIR", t.TempDir())
			a, _ := liveApp()
			a.sidebarMode = mode
			sp := func(s string) *string { return &s }
			a.sb.workspaces = []api.Workspace{{ID: "p1"}, {ID: "w1", IsWorktree: true, ParentWorkspaceID: sp("p1")}}
			a.threads[0].WorkspaceID = sp("w1")
			a.newChat()
			if a.current != "" {
				t.Fatalf("still on %q", a.current)
			}
			got := a.cmpWsSelection("").id
			if mode == "project" && got != "p1" {
				t.Fatalf("project mode: new chat's project %q, want p1", got)
			}
			if mode == "simple" && got == "p1" {
				t.Fatalf("simple mode took the open chat's project")
			}
		})
	}
}
