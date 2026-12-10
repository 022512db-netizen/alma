package threadshttp

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG229ArtifactWorkspace: the artifact workspace a chat with artifacts
// needs is made in Go, as createArtifactWorkspace makes it — on create, on
// turning artifacts on, and by getThread's stale workspace repair.
func TestG229ArtifactWorkspace(t *testing.T) {
	db := routetest.DB(t, schema)
	// The real table's columns createArtifactWorkspace writes.
	exec(t, db, `ALTER TABLE workspaces ADD COLUMN show_in_list INTEGER NOT NULL DEFAULT 1`)
	exec(t, db, `ALTER TABLE workspaces ADD COLUMN created_at TEXT`)
	exec(t, db, `ALTER TABLE workspaces ADD COLUMN updated_at TEXT`)
	data := t.TempDir()
	var synced []sent
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }, DataDir: data, ThreadSync: func(_ context.Context, typ string, v any) error {
		synced = append(synced, sent{typ, string(jsonx.Marshal(v))})
		return nil
	}})
	// wsOf checks the workspace row and folder and returns its id.
	wsOf := func(row *jsonx.Object, name string) string {
		t.Helper()
		id, _ := row.Val("artifactWorkspaceId").(string)
		if id == "" || row.Val("enableArtifacts") != true {
			t.Fatalf("row %s", jsonx.Marshal(row))
		}
		var path, got string
		var temp, shown int
		if err := db.QueryRow(`SELECT path, name, is_temporary, show_in_list FROM workspaces WHERE id = ?`, id).Scan(&path, &got, &temp, &shown); err != nil {
			t.Fatal(err)
		}
		if path != filepath.Join(data, "artifacts", id) || got != name || temp != 0 || shown != 0 {
			t.Fatalf("workspace %s %q %d %d", path, got, temp, shown)
		}
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			t.Fatalf("folder: %v", err)
		}
		return id
	}

	// Created with artifacts on.
	row := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Notes","enableArtifacts":true}`, 201)
	first := wsOf(row, "Artifacts - Notes")
	if len(synced) != 1 || synced[0].typ != "thread_created" {
		t.Fatalf("synced %v", synced)
	}

	// Turned on for a chat without one; again with one: kept.
	thread(t, db, "p", "Plain", `{}`)
	row = routetest.Obj(t, reg, "PUT", "/api/threads/p", `{"enableArtifacts":true}`, 200)
	second := wsOf(row, "Artifacts - Plain")
	row = routetest.Obj(t, reg, "PUT", "/api/threads/p", `{"enableArtifacts":true}`, 200)
	if row.Val("artifactWorkspaceId") != second || second == first {
		t.Fatalf("kept %v (%s, %s)", row.Val("artifactWorkspaceId"), first, second)
	}

	// A workspace gone: getThread makes a new one, updatedAt kept.
	settled(t, db)
	exec(t, db, `PRAGMA foreign_keys = OFF`)
	exec(t, db, `UPDATE chat_threads SET enable_artifacts = 1, artifact_workspace_id = 'gone' WHERE id = 't'`)
	synced = nil
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	repaired := wsOf(got, "Artifacts - T")
	if got.Val("updatedAt") != ts {
		t.Fatalf("updatedAt %v", got.Val("updatedAt"))
	}
	if msgs := got.Val("messages").([]any); len(msgs) != 2 {
		t.Fatalf("messages %d", len(msgs))
	}
	if len(synced) != 0 {
		t.Fatalf("repair broadcast: %v", synced)
	}

	// With the chronology refresh too: the refresh is broadcast as Node
	// broadcasts it (before the repair), the answer carries the new one.
	exec(t, db, `UPDATE chat_threads SET artifact_workspace_id = 'gone2', metadata = '{"activePath":["u","a"],"_activePathRebuilt":true}' WHERE id = 't'`)
	got = routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if id := wsOf(got, "Artifacts - T"); id == repaired {
		t.Fatal("not repaired")
	}
	if len(synced) != 1 || synced[0].typ != "thread_updated" {
		t.Fatalf("synced %v", synced)
	}
	if b, _ := jsonx.Parse([]byte(synced[0].data)); b.(*jsonx.Object).Val("artifactWorkspaceId") != "gone2" {
		t.Fatalf("broadcast row %s", synced[0].data)
	}

	// Kill switch: all three are Node's.
	t.Setenv("ALMA_NODE_ARTIFACT_WORKSPACE", "1")
	exec(t, db, `UPDATE chat_threads SET artifact_workspace_id = 'gone3' WHERE id = 't'`)
	isDefer(t, reg, "GET", "/api/threads/t", "")
	isDefer(t, reg, "POST", "/api/threads", `{"title":"A","enableArtifacts":true}`)
	exec(t, db, `UPDATE chat_threads SET artifact_workspace_id = NULL WHERE id = 't'`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"enableArtifacts":true}`)
}
