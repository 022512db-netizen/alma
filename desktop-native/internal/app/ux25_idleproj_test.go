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
