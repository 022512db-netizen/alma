package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// TestBranchRoot: getBranchRoot's walk — a branch of a branch reaches the
// root, a missing parent or a loop stops it, a thread with no parent is its
// own root (bb9d19a15: a branch's prompt cache key is its root source's).
func TestBranchRoot(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, parent_thread_id TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]any{{"root", nil}, {"b1", "root"}, {"b2", "b1"}, {"orphan", "gone"}, {"x", "y"}, {"y", "x"}} {
		if _, err := db.Exec(`INSERT INTO chat_threads (id, parent_thread_id) VALUES (?, ?)`, r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"root": "root", "b1": "root", "b2": "root", "orphan": "orphan", "x": "y", "y": "x", "unknown": "unknown"} {
		got, err := branchRoot(context.Background(), db, id)
		if err != nil || got != want {
			t.Errorf("branchRoot(%s) = %q, %v; want %q", id, got, err, want)
		}
	}
}
