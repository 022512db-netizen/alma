package skills

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A save's reload scans the chat's workspace, so a project skill it updated
// is still in the cache (Discord: cgyy — "Saved skill not found after
// refresh" for every update to a skill in .alma/skills).
func TestReloadKeepsTheWorkspacesSkills(t *testing.T) {
	e := setup(t)
	ws := filepath.Join(t.TempDir(), "game")
	dir := write(t, filepath.Join(ws, ".alma", "skills"), "round", md("round", "project round", "", "a"))
	write(t, e.personal(), "mine", md("mine", "personal", "", "b"))
	ctx := context.Background()

	has := func() bool {
		_, sorted, err := e.svc.Cache(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, sk := range sorted {
			if sk.Val("path") == dir {
				return true
			}
		}
		return false
	}
	if err := e.svc.Reload(ctx, ws); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Fatal("the workspace's skill is missing after a reload with its workspace")
	}
	if l := e.br.last(t); !strings.Contains(l, `"refresh":{"workspacePath":`) {
		t.Fatalf("Node's refresh without the workspace: %s", l)
	}
	if err := e.svc.Reload(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("a reload without a workspace still lists the project skill")
	}
	if l := e.br.last(t); !strings.Contains(l, `"refresh":{}`) {
		t.Fatalf("refresh effect: %s", l)
	}
}
