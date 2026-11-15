package memories

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The tables memory-service.ts creates (createTables, after its migrations).
const schema = `
CREATE TABLE memories (id TEXT PRIMARY KEY, content TEXT NOT NULL, metadata TEXT NOT NULL, thread_id TEXT, message_id TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, user_id TEXT);
CREATE TABLE memory_metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE memory_archive (id TEXT PRIMARY KEY, original_id TEXT NOT NULL, content TEXT NOT NULL, metadata TEXT NOT NULL, thread_id TEXT, message_id TEXT, user_id TEXT, original_created_at TEXT NOT NULL, original_updated_at TEXT NOT NULL, archived_at TEXT NOT NULL, archived_reason TEXT NOT NULL, archived_by TEXT NOT NULL, merged_into TEXT);
CREATE TABLE memory_sleep_runs (id TEXT PRIMARY KEY, started_at TEXT NOT NULL, ended_at TEXT, status TEXT NOT NULL, trigger TEXT NOT NULL, examined INTEGER NOT NULL DEFAULT 0, archived_exact INTEGER NOT NULL DEFAULT 0, archived_expired INTEGER NOT NULL DEFAULT 0, archived_orphan INTEGER NOT NULL DEFAULT 0, archived_similarity INTEGER NOT NULL DEFAULT 0, archived_llm INTEGER NOT NULL DEFAULT 0, error TEXT, input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0);
`

func setup(t *testing.T) (*sql.DB, *router.Registry, *bool) {
	db := routetest.DB(t, schema)
	ready := true
	reg := router.New("")
	(&Service{DB: func() *sql.DB { return db }, Ready: func(context.Context) (bool, error) { return ready, nil }}).Register(reg)
	return db, reg, &ready
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, reg *router.Registry, target string) string {
	t.Helper()
	return jsonx.MarshalString(routetest.Want(t, reg, "GET", target, "", 200))
}

func wantDefer(t *testing.T, reg *router.Registry, target string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, "GET", target, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("GET %s: err = %v, want defer", target, err)
	}
}

func addMemory(t *testing.T, db *sql.DB, id, meta string, thread any, updated string) {
	t.Helper()
	exec(t, db, `INSERT INTO memories (id, content, metadata, thread_id, message_id, created_at, updated_at, user_id) VALUES (?, ?, ?, ?, NULL, 'c', ?, NULL)`,
		id, "content "+id, meta, thread, updated)
}

func TestListAndGet(t *testing.T) {
	db, reg, _ := setup(t)
	if got := get(t, reg, "/api/memories"); got != `[]` {
		t.Fatalf("empty list = %s", got)
	}
	if got := get(t, reg, "/api/memories?offset=0"); got != `{"items":[],"total":0,"limit":20,"offset":0}` {
		t.Fatalf("empty page = %s", got)
	}
	addMemory(t, db, "a", `{"source":"manual","tags":["x"],"importance":0.9}`, "t1", "2026-01-01")
	addMemory(t, db, "b", `{"source":"chat"}`, nil, "2026-01-03")
	addMemory(t, db, "c", `{}`, "t1", "2026-01-02")

	if got := get(t, reg, "/api/memories/a"); got != `{"id":"a","content":"content a","metadata":{"source":"manual","tags":["x"],"importance":0.9},"threadId":"t1","messageId":null,"userId":null,"createdAt":"c","updatedAt":"2026-01-01"}` {
		t.Fatalf("memory = %s", got)
	}
	o := routetest.Obj(t, reg, "GET", "/api/memories/none", "", 404)
	if o.Val("error") != "Memory not found" {
		t.Fatalf("404 = %s", jsonx.Marshal(o))
	}

	// Newest learned first: created_at, not updated_at (every recall bumps it).
	exec(t, db, `UPDATE memories SET created_at = CASE id WHEN 'a' THEN '2026-02-03' WHEN 'b' THEN '2026-02-01' ELSE '2026-02-02' END`)

	ids := func(v any) string {
		s := ""
		for _, it := range v.([]any) {
			s += it.(*jsonx.Object).Val("id").(string)
		}
		return s
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/memories", "", 200)); got != "acb" {
		t.Fatalf("order = %s", got)
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/memories?threadId=t1", "", 200)); got != "ac" {
		t.Fatalf("thread = %s", got)
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/memories?threadId=", "", 200)); got != "acb" {
		t.Fatalf("empty threadId = %s", got)
	}
	p := routetest.Obj(t, reg, "GET", "/api/memories?limit=1&offset=1&threadId=t1", "", 200)
	if ids(p.Val("items")) != "c" || p.Val("total") != 2.0 || p.Val("limit") != 1.0 || p.Val("offset") != 1.0 {
		t.Fatalf("page = %s", jsonx.Marshal(p))
	}
	// limit=0 is parseInt 0: `limit || 20`.
	p = routetest.Obj(t, reg, "GET", "/api/memories?limit=0", "", 200)
	if p.Val("limit") != 20.0 || p.Val("offset") != 0.0 || ids(p.Val("items")) != "acb" || p.Val("total") != 3.0 {
		t.Fatalf("limit=0 page = %s", jsonx.Marshal(p))
	}

	for _, q := range []string{"?limit=-1", "?limit=1x", "?offset=1.5", "?limit=1&limit=2", "?threadId=a&threadId=b", "?a;b"} {
		wantDefer(t, reg, "/api/memories"+q)
	}
	// Express routes these to handlers before /:id.
	wantDefer(t, reg, "/api/memories/status")
	wantDefer(t, reg, "/api/memories/Rebuild-Progress")

	// A row Node's JSON.parse would throw on: Node answers its 500.
	addMemory(t, db, "bad", `{nope`, nil, "2026-01-04")
	wantDefer(t, reg, "/api/memories/bad")
	wantDefer(t, reg, "/api/memories")
}

func TestNotReady(t *testing.T) {
	_, reg, ready := setup(t)
	*ready = false
	for _, p := range []string{"/api/memories", "/api/memories/stats", "/api/memories/embedding-model", "/api/memories/archive", "/api/memories/x", "/api/memories/sleep/runs"} {
		wantDefer(t, reg, p)
	}
	reg = router.New("")
	(&Service{DB: func() *sql.DB { return nil }, Ready: func(context.Context) (bool, error) { return true, nil }}).Register(reg)
	wantDefer(t, reg, "/api/memories")
	reg = router.New("")
	(&Service{DB: func() *sql.DB { return nil }, Ready: func(context.Context) (bool, error) { return false, errors.New("down") }}).Register(reg)
	wantDefer(t, reg, "/api/memories/stats")
}

func TestStats(t *testing.T) {
	db, reg, _ := setup(t)
	if got := get(t, reg, "/api/memories/stats"); got != `{"total":0,"bySource":{},"byThread":{}}` {
		t.Fatalf("empty stats = %s", got)
	}
	addMemory(t, db, "a", `{"source":"manual"}`, "t9", "1")
	addMemory(t, db, "b", `{"source":"chat"}`, "12", "1")
	addMemory(t, db, "c", `{"source":""}`, "t9", "1")
	addMemory(t, db, "d", `[1]`, nil, "1")
	addMemory(t, db, "e", `"s"`, nil, "1")
	addMemory(t, db, "f", `{"source":"manual"}`, "3", "1")
	// Integer-like keys come first, like a JS object.
	if got := get(t, reg, "/api/memories/stats"); got != `{"total":6,"bySource":{"manual":2,"chat":1,"unknown":3},"byThread":{"3":1,"12":1,"t9":2}}` {
		t.Fatalf("stats = %s", got)
	}
	addMemory(t, db, "g", `{"source":5}`, nil, "1")
	wantDefer(t, reg, "/api/memories/stats")
	exec(t, db, `DELETE FROM memories WHERE id = 'g'`)
	addMemory(t, db, "h", `null`, nil, "1")
	wantDefer(t, reg, "/api/memories/stats")
	exec(t, db, `DELETE FROM memories WHERE id = 'h'`)
	addMemory(t, db, "i", `{"source":"__proto__"}`, nil, "1")
	wantDefer(t, reg, "/api/memories/stats")
}

func TestEmbeddingModel(t *testing.T) {
	db, reg, _ := setup(t)
	if got := get(t, reg, "/api/memories/embedding-model"); got != `{"model":null}` {
		t.Fatalf("none = %s", got)
	}
	exec(t, db, `INSERT INTO memory_metadata VALUES ('embedding_model', '')`)
	if got := get(t, reg, "/api/memories/embedding-model"); got != `{"model":null}` {
		t.Fatalf("empty = %s", got)
	}
	exec(t, db, `UPDATE memory_metadata SET value = 'text-embedding-3-small'`)
	if got := get(t, reg, "/api/memories/embedding-model"); got != `{"model":"text-embedding-3-small"}` {
		t.Fatalf("model = %s", got)
	}
	exec(t, db, `DROP TABLE memory_metadata`)
	wantDefer(t, reg, "/api/memories/embedding-model")
}

func TestArchive(t *testing.T) {
	db, reg, _ := setup(t)
	if got := get(t, reg, "/api/memories/archive"); got != `{"items":[],"total":0}` {
		t.Fatalf("empty = %s", got)
	}
	for i, id := range []string{"x1", "x2", "x3"} {
		run := "r1"
		if i == 2 {
			run = "r2"
		}
		exec(t, db, `INSERT INTO memory_archive VALUES (?, 'o', 'c', '{"source":"auto"}', NULL, NULL, NULL, 'oc', 'ou', ?, 'exact_dup', ?, NULL)`, id, "2026-0"+string(rune('1'+i)), run)
	}
	if got := get(t, reg, "/api/memories/archive?runId=r2"); got != `{"items":[{"id":"x3","originalId":"o","content":"c","metadata":{"source":"auto"},"threadId":null,"messageId":null,"userId":null,"originalCreatedAt":"oc","originalUpdatedAt":"ou","archivedAt":"2026-03","archivedReason":"exact_dup","archivedBy":"r2","mergedInto":null}],"total":3}` {
		t.Fatalf("run = %s", got)
	}
	ids := func(target string) string {
		s := ""
		for _, it := range routetest.Obj(t, reg, "GET", target, "", 200).Val("items").([]any) {
			s += it.(*jsonx.Object).Val("id").(string)
		}
		return s
	}
	if got := ids("/api/memories/archive"); got != "x3x2x1" {
		t.Fatalf("order = %s", got)
	}
	if got := ids("/api/memories/archive?limit=1&offset=1"); got != "x2" {
		t.Fatalf("page = %s", got)
	}
	if got := ids("/api/memories/archive?limit=0&offset="); got != "x3x2x1" {
		t.Fatalf("limit 0 = %s", got)
	}
	if got := ids("/api/memories/ARCHIVE/?runId=r1"); got != "x2x1" {
		t.Fatalf("case/slash = %s", got)
	}
	for _, q := range []string{"?limit=-5", "?offset=a", "?runId=a&runId=b"} {
		wantDefer(t, reg, "/api/memories/archive"+q)
	}
}

func TestSleepRuns(t *testing.T) {
	db, reg, _ := setup(t)
	if got := get(t, reg, "/api/memories/sleep/runs"); got != `{"runs":[]}` {
		t.Fatalf("empty = %s", got)
	}
	exec(t, db, `INSERT INTO memory_sleep_runs (id, started_at, ended_at, status, trigger, examined, archived_exact, error) VALUES ('a', '1', '2', 'completed', 'manual', 4, 1, NULL)`)
	exec(t, db, `INSERT INTO memory_sleep_runs (id, started_at, status, trigger, error) VALUES ('b', '3', 'failed', 'idle', 'interrupted')`)
	if got := get(t, reg, "/api/memories/sleep/runs?limit=1"); got != `{"runs":[{"id":"b","startedAt":"3","endedAt":null,"status":"failed","trigger":"idle","examined":0,"archivedExact":0,"archivedExpired":0,"archivedOrphan":0,"archivedSimilarity":0,"archivedLlm":0,"inputTokens":0,"outputTokens":0,"error":"interrupted"}]}` {
		t.Fatalf("runs = %s", got)
	}
	if n := len(routetest.Obj(t, reg, "GET", "/api/memories/sleep/runs?limit=", "", 200).Val("runs").([]any)); n != 2 {
		t.Fatalf("default limit: %d runs", n)
	}
	wantDefer(t, reg, "/api/memories/sleep/runs?limit=1e2")
}
