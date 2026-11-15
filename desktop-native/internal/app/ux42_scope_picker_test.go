package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx42ScopePicker(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() { cvLocalPath = old; ux39Scope, ux39Loaded = "", false; ux42 = ux42State{} })
	ux39Scope, ux39Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "wt", Name: "proj-wt", IsWorktree: true, ParentWorkspaceID: sp("p")},
		{ID: "q", Name: "Other"},
		{ID: "r", Name: "Third"},
		{ID: "tmp", Name: "Temp Workspace", IsTemporary: true},
	}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "b", Title: "B", WorkspaceID: sp("wt")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
		{ID: "d", Title: "D", WorkspaceID: sp("r")},
		{ID: "e", Title: "E"},
	}
	ids := func() (out []string) {
		for _, i := range a.sbVisible() {
			out = append(out, a.threads[i].ID)
		}
		return
	}
	if got := a.ux42Projects(""); len(got) != 3 {
		t.Fatalf("projects %d", len(got))
	}
	if got := a.ux42Projects("thi"); len(got) != 1 || got[0].ID != "r" {
		t.Fatalf("search %v", got)
	}
	if a.ux42Label() != "" {
		t.Fatal("label while all show")
	}
	ux42.open = true
	a.ux42Pick("p", true) // Shift: add, stay open
	a.ux42Pick("q", true)
	if !ux42.open {
		t.Fatal("shift-click closed the list")
	}
	if got := ids(); len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("two projects: %v", got)
	}
	if a.ux42Label() != "2 projects" || a.ux39Active() != "" {
		t.Fatalf("label %q active %q", a.ux42Label(), a.ux39Active())
	}
	if lbl, _ := a.ux39MenuLabel(&a.threads[2]); lbl != "Show all projects" {
		t.Fatalf("menu %q", lbl)
	}
	a.ux42Pick("p", true) // Shift again drops it
	if got := ids(); len(got) != 1 || got[0] != "c" {
		t.Fatalf("dropped: %v", got)
	}
	a.ux42Pick("r", false) // a plain click keeps to one and closes
	if ux42.open || a.ux39Active() != "r" || a.ux42Label() != "Third" {
		t.Fatalf("single: open %v active %q", ux42.open, a.ux39Active())
	}
	ux39Loaded = false // remembered
	if a.ux39Active() != "r" {
		t.Fatal("not remembered")
	}
	ux42.open = true
	a.ux42Pick("", false)
	if len(ids()) != 5 || ux42.open {
		t.Fatalf("all: %v", ids())
	}
}
