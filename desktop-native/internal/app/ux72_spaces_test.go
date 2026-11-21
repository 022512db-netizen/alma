package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx72Spaces(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "wt", Name: "proj-wt", IsWorktree: true, ParentWorkspaceID: sp("p")},
		{ID: "q", Name: "Other"},
		{ID: "r", Name: "Third"},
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
	a.ux39Set("r") // a one-off filter first
	work := a.ux72Create("  Work ")
	if work == "" || a.ux72Cur() == nil || a.ux72Cur().Name != "Work" || ux39Scope != "" {
		t.Fatalf("create: %q %+v scope %q", work, a.ux72Cur(), ux39Scope)
	}
	if got := ids(); len(got) != 0 { // an empty workspace keeps to nothing
		t.Fatalf("empty workspace lists %v", got)
	}
	if a.ux39Active() != "" || a.ux42Label() != "Work" {
		t.Fatalf("active %q label %q", a.ux39Active(), a.ux42Label())
	}
	ux42.open = true
	a.ux42Pick("p", false) // checks the project into the workspace, stays open
	if !ux42.open || a.ux72SpaceOf("p") != work {
		t.Fatalf("toggle in: open %v space %q", ux42.open, a.ux72SpaceOf("p"))
	}
	if got := ids(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("work lists %v", got)
	}
	if a.ux39Active() != "p" {
		t.Fatalf("new chat project %q", a.ux39Active())
	}
	home := a.ux72Create("Home")
	a.ux72Move("p", home) // one workspace at most
	a.ux72Move("q", home)
	if a.ux72SpaceOf("p") != home || len(a.ux72Spaces()[0].Projects) != 0 {
		t.Fatalf("move: %+v", a.ux72Spaces())
	}
	if got := ids(); len(got) != 3 {
		t.Fatalf("home lists %v", got)
	}
	a.ux72Rename(home, "House")
	if a.ux42Label() != "House" {
		t.Fatalf("rename: %q", a.ux42Label())
	}
	ux72Loaded = false // the pick is remembered
	if a.ux72Cur() == nil || a.ux72Cur().ID != home {
		t.Fatal("pick not remembered")
	}
	a.ux42Pick("space:"+work, false)
	if ux42.open || a.ux72Cur().ID != work {
		t.Fatal("pick workspace")
	}
	a.ux72Joined("r") // a project added while Work is in view joins it
	if a.ux72SpaceOf("r") != work {
		t.Fatal("joined")
	}
	a.ux42Pick("", false) // All
	if a.ux72Cur() != nil || len(ids()) != 5 {
		t.Fatalf("all: %v", ids())
	}
	a.ux42Pick("space:"+home, false)
	a.ux72Delete(home)
	if a.ux72Cur() != nil || len(a.ux72Spaces()) != 1 || len(ids()) != 5 {
		t.Fatalf("delete: %+v %v", a.ux72Spaces(), ids())
	}
	a.ux42Pick("space:"+work, false)
	a.ux42Pick("q", true) // no workspace: a one-off filter leaves it
	a.ux39Set("q")
	if a.ux72Cur() != nil || a.ux39Active() != "q" {
		t.Fatal("one-off filter kept the workspace")
	}
	ux42.editing, ux42.edit = "+new", "Side"
	a.ux42Commit()
	if a.ux72Cur() == nil || a.ux72Cur().Name != "Side" || ux42.editing != "" {
		t.Fatal("commit new")
	}
}

// TestUx72SwitchDropsOpenProject: the open chat's project stays in its own
// workspace when another one is picked (Discord: Sloan, 0.4.956).
func TestUx72SwitchDropsOpenProject(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}, {ID: "q", Name: "Other"}}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
	}
	wa := a.ux72Create("A")
	a.ux72Move("p", wa)
	wb := a.ux72Create("B")
	a.ux72Move("q", wb)
	a.ux72Select(wa)
	a.current = "a" // a chat of Proj is open
	a.sbProjBuild()
	a.ux72Select(wb)
	var got []string
	for _, i := range a.sbVisible() {
		got = append(got, a.threads[i].ID)
	}
	if len(got) != 1 || got[0] != "c" {
		t.Fatalf("workspace B lists %v, want [c]", got)
	}
	a.sbProjBuild()
	for _, g := range a.sb.proj.groups {
		if g.id == "p" {
			t.Fatalf("workspace B shows project p: %+v", a.sb.proj.groups)
		}
	}
	// A one-off project filter still keeps the open chat in sight.
	a.ux39Set("q")
	got = got[:0]
	for _, i := range a.sbVisible() {
		got = append(got, a.threads[i].ID)
	}
	if len(got) != 2 {
		t.Fatalf("one-off filter lists %v, want the open chat too", got)
	}
}
