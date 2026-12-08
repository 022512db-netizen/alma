package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// A project row's box adds it to the filter without Shift and keeps the
// list open; the row itself still keeps to that one project (Discord: EC).
func TestUx42CheckboxPicksSeveral(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() { cvLocalPath = old; ux39Scope, ux39Loaded = "", false; ux42 = ux42State{} })
	ux39Scope, ux39Loaded = "", true

	sp := func(s string) *string { return &s }
	a, _ := liveApp()
	a.settingsTree = map[string]any{}
	a.current = ""
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Atlas"}, {ID: "q", Name: "Beacon"}, {ID: "r", Name: "Comet"}}
	a.threads = []api.Thread{
		{ID: "a", Title: "Atlas notes", WorkspaceID: sp("p")},
		{ID: "b", Title: "Beacon notes", WorkspaceID: sp("q")},
		{ID: "c", Title: "Comet notes", WorkspaceID: sp("r")},
	}
	a.sidebarShown = true
	a.sbTouch()
	tt := ui.NewTester(a.View, 1100, 760)
	tt.SetScale(2)
	frames := func() {
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if err := tt.Click("Workspaces and projects"); err != nil {
		t.Fatal(err)
	}
	frames()
	if err := tt.Click("Add Atlas to the filter"); err != nil {
		t.Fatal(err)
	}
	frames()
	if err := tt.Click("Add Beacon to the filter"); err != nil {
		t.Fatal(err)
	}
	frames()
	revealShot(tt, "ux42-check")
	if !ux42.open {
		t.Fatal("the box closed the list")
	}
	if !a.ux39In("p") || !a.ux39In("q") || a.ux39In("r") {
		t.Fatalf("scope %v", a.ux39Scopes())
	}
	if err := tt.Click("Take Atlas out of the filter"); err != nil {
		t.Fatal(err)
	}
	frames()
	if a.ux39In("p") || !a.ux39In("q") || !ux42.open {
		t.Fatalf("dropped: %v open %v", a.ux39Scopes(), ux42.open)
	}
	rs := tt.FindAll("Comet") // the list's row, drawn over the sidebar's
	if len(rs) == 0 {
		t.Fatal("no Comet row")
	}
	r := rs[len(rs)-1]
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2) // the row: one project, closes
	frames()
	if ux42.open || a.ux39Active() != "r" {
		t.Fatalf("row click: open %v scope %v", ux42.open, a.ux39Scopes())
	}
}

// A project is renamed in place from its right-click menu (Discord: jym):
// the new name lands on the workspace, an empty or unchanged one is kept,
// and the edit row closes either way.
func TestUx42RenameProject(t *testing.T) {
	t.Cleanup(func() { ux42 = ux42State{} })
	a := &App{}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}}
	ux42 = ux42State{editing: "proj:p", edit: "  New name  "}
	a.ux42Commit()
	if a.sb.workspaces[0].Name != "New name" || ux42.editing != "" {
		t.Fatalf("renamed %q editing %q", a.sb.workspaces[0].Name, ux42.editing)
	}
	ux42 = ux42State{editing: "proj:p", edit: "   "}
	a.ux42Commit()
	if a.sb.workspaces[0].Name != "New name" || ux42.editing != "" {
		t.Fatalf("empty name %q editing %q", a.sb.workspaces[0].Name, ux42.editing)
	}
}
