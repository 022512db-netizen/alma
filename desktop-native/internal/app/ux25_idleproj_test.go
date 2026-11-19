package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Empty projects older than a day go to the end, folded under one row; a
// new empty project stays; one empty project alone doesn't fold.
func TestUx25IdleProjects(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	old := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	fresh := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	ws := func(id, name, at string) api.Workspace { return api.Workspace{ID: id, Name: name, CreatedAt: at} }
	a.sb.workspaces = []api.Workspace{ws("a", "Alpha", old), ws("b", "Beta", old), ws("c", "Gamma", old), ws("d", "Delta", fresh), ws("e", "Eps", old)}
	wid := "c"
	a.threads = []api.Thread{{ID: "t1", Title: "One", WorkspaceID: &wid, UpdatedAt: old}}
	a.threadsReady = true
	order := func() (heads []string, fold int) {
		a.sb.projKey = sbProjKey{}
		a.sb.proj.rev++
		a.sbProjBuild()
		for _, it := range a.sb.projItems {
			switch it.kind {
			case sbPKHeader:
				heads = append(heads, a.sb.proj.groups[it.g].id)
			case sbPKIdleFold:
				fold = it.hidden
				heads = append(heads, "|")
			}
		}
		return
	}
	heads, fold := order()
	if fold != 3 || len(heads) != 3 || heads[2] != "|" {
		t.Fatalf("folded: %v, fold %d (want c and d, then a fold of a, b, e)", heads, fold)
	}
	a.sb.projIdleShown = true
	if heads, _ := order(); len(heads) != 6 || heads[2] != "|" {
		t.Fatalf("opened: %v", heads)
	}
	a.sb.projIdleShown = false
	a.sb.workspaces = a.sb.workspaces[2:] // c, d, e: only e is idle
	if heads, fold := order(); fold != 0 || len(heads) != 3 {
		t.Fatalf("one empty project folded: %v", heads)
	}
}

// With the list kept to one project, the other projects are left out, not
// shown (and folded) as empty ones: their threads are only out of scope
// (Discord: Been, "9 个空项目").
func TestUx39ScopeHidesOtherProjects(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	old := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	ws := func(id, name string) api.Workspace { return api.Workspace{ID: id, Name: name, CreatedAt: old} }
	a.sb.workspaces = []api.Workspace{ws("a", "Alpha"), ws("b", "Beta"), ws("c", "Gamma"), ws("e", "Eps")}
	wa, wb, wc := "a", "b", "c"
	a.threads = []api.Thread{
		{ID: "t1", Title: "One", WorkspaceID: &wa, UpdatedAt: old},
		{ID: "t2", Title: "Two", WorkspaceID: &wb, UpdatedAt: old},
		{ID: "t3", Title: "Three", WorkspaceID: &wc, UpdatedAt: old},
	}
	a.threadsReady = true
	defer func() { ux39Scope, ux39Loaded = "", false }()
	ux39Scope, ux39Loaded = "a", true
	a.sb.projKey = sbProjKey{}
	a.sb.proj.rev++
	a.sbProjBuild()
	var heads []string
	for _, it := range a.sb.projItems {
		switch it.kind {
		case sbPKHeader:
			heads = append(heads, a.sb.proj.groups[it.g].id)
		case sbPKIdleFold:
			t.Fatalf("projects out of scope folded as %d empty ones", it.hidden)
		}
	}
	if len(heads) != 1 || heads[0] != "a" {
		t.Fatalf("headers %v, want only a", heads)
	}
}
