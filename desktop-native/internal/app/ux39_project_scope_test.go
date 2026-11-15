package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx39ProjectScope(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() { cvLocalPath = old; ux39Scope, ux39Loaded = "", false })
	ux39Scope, ux39Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "wt", Name: "proj-wt", IsWorktree: true, ParentWorkspaceID: sp("p")},
		{ID: "q", Name: "Other"},
	}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "b", Title: "B", WorkspaceID: sp("wt")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
		{ID: "d", Title: "D"},
	}
	ids := func() (out []string) {
		for _, i := range a.sbVisible() {
			out = append(out, a.threads[i].ID)
		}
		return
	}
	if lbl, ok := a.ux39MenuLabel(&a.threads[1]); !ok || lbl != "Filter by Proj" {
		t.Fatalf("label %q %v", lbl, ok)
	}
	if _, ok := a.ux39MenuLabel(&a.threads[3]); ok {
		t.Fatal("a thread outside projects offers a filter")
	}
	if lbl, ok := a.ux40NewLabel(&a.threads[0]); !ok || lbl != "New thread in Proj" {
		t.Fatalf("new label %q", lbl)
	}
	a.sb.workspaces[1].WorktreeBranch = sp("feat/x")
	if lbl, _ := a.ux40NewLabel(&a.threads[1]); lbl != "New thread on feat/x" {
		t.Fatalf("branch label %q", lbl)
	}
	if _, ok := a.ux40NewLabel(&a.threads[3]); ok {
		t.Fatal("new-in offered outside a project")
	}
	a.ux39Toggle(&a.threads[1]) // a worktree's thread scopes to its project
	if got := ids(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("scoped %v", got)
	}
	a.current = "d" // the open thread stays listed
	if got := ids(); len(got) != 3 {
		t.Fatalf("open thread dropped: %v", got)
	}
	if lbl, _ := a.ux39MenuLabel(&a.threads[0]); lbl != "Show all projects" {
		t.Fatalf("label %q", lbl)
	}
	a.newChat() // a new chat starts in the list's project
	if sel := a.cmpWsSelection(""); sel.id != "p" {
		t.Fatalf("new chat in %q", sel.id)
	}
	ux39Loaded = false // remembered
	if a.ux39Active() != "p" {
		t.Fatal("scope not remembered")
	}
	a.sb.workspaces = a.sb.workspaces[2:] // the project is gone: no filter
	a.sbTouch()
	if got := ids(); len(got) != 4 {
		t.Fatalf("gone project still filters: %v", got)
	}
	a.ux39Set("")
	if a.ux39Active() != "" {
		t.Fatal("not cleared")
	}
}
