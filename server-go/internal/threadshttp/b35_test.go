package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestB35ClearInactive: Node's candidate SQL, minus the threads busy in Go
// and the missing ones; the dry run from the query (exactly "1") or the
// body (exactly true); the real run through deleteOne and the mapping
// delete. Anything Go does not read as Node does defers.
func TestB35ClearInactive(t *testing.T) {
	node, busy, svc, obj, def := setupB29(t)
	db := svc.DB()
	exec(t, db, `ALTER TABLE channel_mappings ADD COLUMN platform TEXT`)
	exec(t, db, `ALTER TABLE channel_mappings ADD COLUMN is_active INTEGER`)
	exec(t, db, `CREATE TABLE thread_diff_stats_cache (id TEXT PRIMARY KEY)`)
	for _, id := range []string{"x1", "x2", "x3", "xbusy", "xbad"} {
		exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES (?, 'T', '2026-01-01', '2026-01-01')`, id)
	}
	exec(t, db, `UPDATE chat_threads SET metadata = '{oops' WHERE id = 'xbad'`)
	for _, m := range [][4]any{
		{"m1", "x1", "telegram", 0}, {"m2", "x2", "telegram", 0}, {"m3", "x2", "telegram", 1},
		{"m4", "x3", "feishu", 0}, {"m5", "gone", "telegram", 0}, {"m6", "xbusy", "telegram", 0},
		{"m7", "xbad", "telegram", 1},
	} {
		exec(t, db, `INSERT INTO channel_mappings (id, thread_id, platform, is_active) VALUES (?, ?, ?, ?)`, m[0], m[1], m[2], m[3])
	}
	const path = "/api/channels/telegram/clear-inactive"
	// Without the write gate (not TURNS): Node's.
	def("POST", path+"?dryRun=1", "")
	gate := &b30Gate{}
	svc.BeginWrite = gate.begin
	busy["xbusy"] = true

	dry := `{"count":1,"threadIds":["x1"]}`
	for _, c := range []struct{ target, body string }{
		{path + "?dryRun=1", ""},
		{path, `{"dryRun":true}`},
		{path + "?dryRun=1", `{"dryRun":false}`},
	} {
		if got := string(jsonx.Marshal(obj("POST", c.target, c.body, 200))); got != dry {
			t.Errorf("%s %s: %s", c.target, c.body, got)
		}
	}
	def("POST", path+"?dryRun=1&dryRun=1", "")
	def("POST", path+"?dryRun=1;x", "")
	def("POST", path, `[1]`)
	def("POST", path, `{"dryRun":"\ud800"}`)
	// A candidate whose metadata JSON.parse throws: Node's 500.
	exec(t, db, `UPDATE channel_mappings SET is_active = 0 WHERE id = 'm7'`)
	def("POST", path+"?dryRun=1", "")
	exec(t, db, `UPDATE channel_mappings SET is_active = 1 WHERE id = 'm7'`)

	n := node.count()
	got := obj("POST", path, `{"dryRun":1}`, 200)
	if s := string(jsonx.Marshal(got)); s != `{"deletedCount":1,"deleted":["x1"]}` {
		t.Fatalf("clear: %s", s)
	}
	if op := node.last(t); node.count() != n+1 || op.Val("op") != "deleted" || op.Val("threadId") != "x1" {
		t.Fatalf("Node ops: %s", jsonx.Marshal(op))
	}
	var left []string
	rows, err := db.Query(`SELECT id FROM channel_mappings ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		left = append(left, id)
	}
	rows.Close()
	if s := strings.Join(left, ","); s != "m2,m3,m4,m5,m6,m7" {
		t.Fatalf("mappings left: %s", s)
	}
	if gate.opened != 1 || gate.ended != 1 {
		t.Fatalf("gate opened %d ended %d", gate.opened, gate.ended)
	}
}
