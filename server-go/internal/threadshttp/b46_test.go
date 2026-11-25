package threadshttp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestB46DeleteThread: with the write gate (TURNS) an idle thread is
// deleted here and Node's cleanup op follows; a missing one is a 404; a
// busy, generating or unmappable one is Node's.
func TestB46DeleteThread(t *testing.T) {
	db, reg, svc := setupB26(t)
	settled(t, db)
	node := &b29Node{resp: func(*jsonx.Object) *jsonx.Object { return statusBody(200, map[string]any{"ok": true}) }}
	obj := func(method, target, body string, status int) *jsonx.Object {
		return routetest.Obj(t, reg, method, target, body, status)
	}
	def := func(method, target, body string) { isDefer(t, reg, method, target, body) }
	exec(t, db, `CREATE TABLE thread_diff_stats_cache (id TEXT PRIMARY KEY)`)
	def("DELETE", "/api/threads/t", "") // no gate: Node's
	svc.Node = node.call
	gate := &b30Gate{}
	svc.BeginWrite = gate.begin
	thread(t, db, "gen", "T", `{}`)
	exec(t, db, `UPDATE chat_threads SET is_generating = 1 WHERE id = 'gen'`)
	thread(t, db, "bad", "T", `{oops`)
	exec(t, db, `INSERT INTO workspaces (id) VALUES ('w1')`)
	exec(t, db, `UPDATE chat_threads SET workspace_id = 'w1' WHERE id = 't'`)
	exec(t, db, `INSERT INTO thread_diff_stats_cache (id) VALUES ('t')`)

	if got := string(jsonx.Marshal(obj("DELETE", "/api/threads/none", "", 404))); got != `{"error":"Thread not found"}` {
		t.Fatalf("missing: %s", got)
	}
	def("DELETE", "/api/threads/gen", "")
	def("DELETE", "/api/threads/bad", "")
	gate.busy = true
	def("DELETE", "/api/threads/t", "")
	gate.busy = false
	if node.count() != 0 {
		t.Fatalf("Node called %d times", node.count())
	}

	rec, err := routetest.Do(t, reg, "DELETE", "/api/threads/t", "")
	if err != nil || rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("delete: %v %d %q", err, rec.Code, rec.Body.String())
	}
	// Recently Deleted: the rows go to thread_trash, and the chat's
	// workspace is not handed to cleanup until the entry is purged.
	if op := node.last(t); op.Val("op") != "deleted" || op.Val("threadId") != "t" || op.Val("workspaceId") != "" {
		t.Fatalf("Node op: %s", jsonx.Marshal(op))
	}
	var title, ws, payload string
	var count int
	if err := db.QueryRow(`SELECT title, workspace_id, message_count, payload FROM thread_trash WHERE thread_id = 't'`).Scan(&title, &ws, &count, &payload); err != nil || title != "T" || ws != "w1" || count != 2 {
		t.Fatalf("thread_trash: %q %q %d %v", title, ws, count, err)
	}
	var snap struct {
		Version int                         `json:"version"`
		Tables  map[string][]map[string]any `json:"tables"`
	}
	if err := json.Unmarshal([]byte(payload), &snap); err != nil || snap.Version != 1 || len(snap.Tables["chat_threads"]) != 1 || len(snap.Tables["chat_messages"]) != 2 || snap.Tables["chat_threads"][0]["workspace_id"] != "w1" {
		t.Fatalf("payload: %v %s", err, payload)
	}

	// ?permanent=1 skips the trash and hands the workspace on; so does an incognito chat.
	for _, c := range []struct{ id, query, incognito string }{{"p", "?permanent=1", "0"}, {"i", "", "1"}} {
		thread(t, db, c.id, "T", `{}`)
		exec(t, db, `UPDATE chat_threads SET workspace_id = 'w1', is_incognito = ? WHERE id = ?`, c.incognito, c.id)
		if rec, err := routetest.Do(t, reg, "DELETE", "/api/threads/"+c.id+c.query, ""); err != nil || rec.Code != 204 {
			t.Fatalf("delete %s: %v %d", c.id, err, rec.Code)
		}
		if op := node.last(t); op.Val("threadId") != c.id || op.Val("workspaceId") != "w1" {
			t.Fatalf("%s: Node op %s", c.id, jsonx.Marshal(op))
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM thread_trash WHERE thread_id = ?`, c.id).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s trashed: %d %v", c.id, n, err)
		}
	}
	for _, q := range []string{`SELECT COUNT(*) FROM chat_threads WHERE id = 't'`, `SELECT COUNT(*) FROM chat_messages WHERE thread_id = 't'`, `SELECT COUNT(*) FROM thread_diff_stats_cache`} {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d %v", q, n, err)
		}
	}
	if gate.opened != gate.ended {
		t.Fatalf("gate opened %d ended %d", gate.opened, gate.ended)
	}
}

// TestB46SwitchThread: the source thread's active mappings move to the
// target, each through setActiveChannelMapping (deactivate the chat's
// mappings, reactivate the target's or insert one); Node's checks in its
// order; anything Go does not read as Node does defers.
func TestB46SwitchThread(t *testing.T) {
	_, _, svc, obj, def := setupB29(t)
	db := svc.DB()
	for _, c := range []string{"platform TEXT", "external_chat_id TEXT", "external_user_id TEXT", "is_active INTEGER", "created_at TEXT", "updated_at TEXT"} {
		exec(t, db, `ALTER TABLE channel_mappings ADD COLUMN `+c)
	}
	thread(t, db, "src", "Source", `{}`)
	thread(t, db, "dst", "Target", `{}`)
	thread(t, db, "old", "Old", `{}`)
	thread(t, db, "bad", "T", `{oops`)
	for _, m := range [][6]any{
		{"m1", "src", "telegram", "c1", "u1", 1},
		{"m2", "src", "discord", "c2", "u2", 0},
		{"m3", "dst", "telegram", "c1", "u1", 0}, // reactivated
		{"m4", "old", "telegram", "c1", "u1", 1}, // deactivated
		{"m5", "src", "feishu", "c3", "u3", 1},   // a new row for dst
		{"m6", "old", "telegram", "c9", "u9", 1}, // another chat: untouched
	} {
		exec(t, db, `INSERT INTO channel_mappings (id, thread_id, platform, external_chat_id, external_user_id, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'c', 'u')`, m[0], m[1], m[2], m[3], m[4], m[5])
	}
	const path = "/api/threads/dst/switch"
	for _, c := range []struct {
		target, body string
		status       int
		want         string
	}{
		{"/api/threads/none/switch", `{"sourceThreadId":"src"}`, 404, `{"error":"Target thread not found"}`},
		{path, ``, 400, `{"error":"sourceThreadId is required"}`},
		{path, `{"sourceThreadId":""}`, 400, `{"error":"sourceThreadId is required"}`},
		{path, `{"sourceThreadId":0}`, 400, `{"error":"sourceThreadId is required"}`},
		{path, `{"sourceThreadId":"nomaps"}`, 404, `{"error":"No channel mapping found for source thread"}`},
	} {
		if got := string(jsonx.Marshal(obj("POST", c.target, c.body, c.status))); got != c.want {
			t.Errorf("%s %s: %s", c.target, c.body, got)
		}
	}
	def("POST", path, `{"sourceThreadId":5}`)
	def("POST", path, `[1]`)
	def("POST", "/api/threads/bad/switch", `{"sourceThreadId":"src"}`)
	exec(t, db, `UPDATE channel_mappings SET is_active = 'yes' WHERE id = 'm2'`)
	def("POST", path, `{"sourceThreadId":"src"}`)
	exec(t, db, `UPDATE channel_mappings SET is_active = 0 WHERE id = 'm2'`)

	if got := string(jsonx.Marshal(obj("POST", path, `{"sourceThreadId":"src"}`, 200))); got != `{"success":true,"switched":2,"targetThread":{"id":"dst","title":"Target"}}` {
		t.Fatalf("switch: %s", got)
	}
	rows, err := db.Query(`SELECT thread_id, platform, external_chat_id, is_active, updated_at = 'u' FROM channel_mappings ORDER BY platform, external_chat_id, thread_id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var th, p, c string
		var a, same int
		_ = rows.Scan(&th, &p, &c, &a, &same)
		got = append(got, th+"/"+p+"/"+c+"/"+itoaB46(a)+"/"+itoaB46(same))
	}
	rows.Close()
	want := "src/discord/c2/0/1,dst/feishu/c3/1/0,src/feishu/c3/0/0,dst/telegram/c1/1/0,old/telegram/c1/0/0,src/telegram/c1/0/0,old/telegram/c9/1/1"
	if s := strings.Join(got, ","); s != want {
		t.Fatalf("mappings:\n%s\nwant\n%s", s, want)
	}
}

func itoaB46(n int) string { return string(rune('0' + n)) }
