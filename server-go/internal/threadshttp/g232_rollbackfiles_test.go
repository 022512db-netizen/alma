package threadshttp

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/snapshots"
)

// G232: while Node is idle a rollback's files are restored in Go.
func TestG232RollbackFiles(t *testing.T) {
	run := func(t *testing.T, idle bool) (*fakeNode, string, string) {
		ws := t.TempDir()
		if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("before"), 0o644); err != nil {
			t.Fatal(err)
		}
		snap, err := snapshots.Get(ws).Create("turn")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("after"), 0o644); err != nil {
			t.Fatal(err)
		}
		node := &fakeNode{reply: filesOK([]any{"x.txt"})}
		db := routetest.DB(t, schema)
		reg := router.New("")
		Register(reg, &Service{DB: func() *sql.DB { return db }, Node: node.call,
			ThreadSync: func(context.Context, string, any) error { return nil },
			NodeIdle:   func() bool { return idle }})
		exec(t, db, `INSERT INTO workspaces (id, name, path) VALUES ('w', 'W', ?)`, ws)
		settled(t, db)
		exec(t, db, `UPDATE chat_threads SET workspace_id = 'w'`)
		exec(t, db, `UPDATE chat_messages SET metadata = ? WHERE id = 'u'`, `{"snapshotId":"`+snap.ID+`"}`)
		r := routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`, 200)
		b, _ := os.ReadFile(filepath.Join(ws, "a.txt"))
		return node, string(b), js(r)
	}

	t.Run("idle", func(t *testing.T) {
		node, a, r := run(t, true)
		if len(node.ops) != 0 || a != "before" {
			t.Fatalf("node ops %v, a.txt %q", node.ops, a)
		}
		if !strings.Contains(r, `"restoredFiles":["a.txt"]`) || !strings.Contains(r, `"backupPath":`) {
			t.Fatalf("response %s", r)
		}
	})
	t.Run("node up", func(t *testing.T) {
		node, a, _ := run(t, false)
		if len(node.ops) != 1 || a != "after" {
			t.Fatalf("node ops %v, a.txt %q", node.ops, a)
		}
	})
	t.Run("kill switch", func(t *testing.T) {
		t.Setenv("ALMA_NODE_ROLLBACK_FILES", "1")
		node, a, _ := run(t, true)
		if len(node.ops) != 1 || a != "after" {
			t.Fatalf("node ops %v, a.txt %q", node.ops, a)
		}
	})
}
