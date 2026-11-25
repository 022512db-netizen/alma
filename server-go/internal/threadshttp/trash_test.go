package threadshttp

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestTrashPayloadNodeBytes: the Recently Deleted payload is the bytes
// snapshotThreadToTrash's JSON.stringify writes — keys in Node's order
// (version, then the tables in THREAD_TRASH_TABLES order, each row's
// columns as SELECT * returns them), a BOOLEAN column's 0 as 0 (not
// false), a BLOB as a Buffer's JSON, no HTML escaping, JavaScript's
// numbers, and [] for a table the profile lacks.
func TestTrashPayloadNodeBytes(t *testing.T) {
	db := routetest.DB(t, `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, is_generating BOOLEAN DEFAULT FALSE, is_incognito INTEGER DEFAULT 0,
 workspace_id TEXT, artifact_workspace_id TEXT, metadata TEXT);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, parent_tool_call_id TEXT, message TEXT, blob BLOB, score REAL);
CREATE TABLE thread_trash (thread_id TEXT PRIMARY KEY, title TEXT NOT NULL, workspace_id TEXT, artifact_workspace_id TEXT,
 message_count INTEGER NOT NULL DEFAULT 0, deleted_at TEXT NOT NULL, payload TEXT NOT NULL);
`)
	exec(t, db, `INSERT INTO chat_threads (id, title, workspace_id, metadata) VALUES ('t', 'T <b>&', 'w', '{"a":1}')`)
	exec(t, db, `INSERT INTO chat_messages VALUES ('m1', 't', NULL, 'x', x'0102', 0.5)`)
	exec(t, db, `INSERT INTO chat_messages VALUES ('m2', 't', 'c1', 'y', NULL, 1e21)`)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck
	rows, err := rawRows(ctx, tx, `SELECT * FROM "chat_threads" WHERE "id" = ?`, "t")
	if err != nil || len(rows) != 1 {
		t.Fatalf("row: %v %d", err, len(rows))
	}
	if ok, err := trashThread(ctx, tx, rows[0]); !ok || err != nil {
		t.Fatalf("trash: %v %v", ok, err)
	}
	var title, ws, payload string
	var count int
	if err := tx.QueryRow(`SELECT title, workspace_id, message_count, payload FROM thread_trash WHERE thread_id = 't'`).Scan(&title, &ws, &count, &payload); err != nil {
		t.Fatal(err)
	}
	want := `{"version":1,"tables":{"chat_threads":[{"id":"t","title":"T <b>&","is_generating":0,"is_incognito":0,"workspace_id":"w","artifact_workspace_id":null,"metadata":"{\"a\":1}"}],` +
		`"chat_messages":[{"id":"m1","thread_id":"t","parent_tool_call_id":null,"message":"x","blob":{"type":"Buffer","data":[1,2]},"score":0.5},` +
		`{"id":"m2","thread_id":"t","parent_tool_call_id":"c1","message":"y","blob":null,"score":1e+21}],` +
		`"turn_contexts":[],"reference_links":[],"reference_snippets":[],"usage_records":[]}}`
	if title != "T <b>&" || ws != "w" || count != 1 || payload != want {
		t.Fatalf("entry %q %q %d\n got %s\nwant %s", title, ws, count, payload, want)
	}
}
