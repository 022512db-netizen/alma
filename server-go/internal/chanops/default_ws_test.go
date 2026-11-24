package chanops

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const wsSchema = `CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL, name TEXT NOT NULL,
	is_temporary INTEGER NOT NULL DEFAULT 0, show_in_list INTEGER NOT NULL DEFAULT 1,
	is_session INTEGER NOT NULL DEFAULT 0, is_worktree INTEGER NOT NULL DEFAULT 0,
	auto_worktree INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`

// TestDefaultWorkspaceCreated: a fresh database's first channel turn gets
// getOrCreateDefaultWorkspace's row from Go (G21), once.
func TestDefaultWorkspaceCreated(t *testing.T) {
	db := routetest.DB(t, wsSchema)
	dir := t.TempDir()
	ctx := context.Background()
	id, err := Workspace(ctx, db, nil, dir, "feishu", "oc_1")
	if err != nil || id == "" {
		t.Fatalf("%q %v", id, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "workspaces", "default")); err != nil || !st.IsDir() {
		t.Fatalf("directory: %v", err)
	}
	var name string
	var tmp, show, n int
	if err := db.QueryRow(`SELECT name, is_temporary, show_in_list, (SELECT count(*) FROM workspaces) FROM workspaces WHERE id = ?`, id).Scan(&name, &tmp, &show, &n); err != nil {
		t.Fatal(err)
	}
	if name != "Default" || tmp != 0 || show != 1 || n != 1 {
		t.Fatalf("%q tmp=%d show=%d rows=%d", name, tmp, show, n)
	}
	again, err := DefaultWorkspace(ctx, db, dir)
	if err != nil || again != id {
		t.Fatalf("second call: %q %v", again, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM workspaces`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows %d %v", n, err)
	}
	if _, err := DefaultWorkspace(ctx, db, ""); err != ErrNode {
		t.Fatalf("no userData: %v", err)
	}
}
