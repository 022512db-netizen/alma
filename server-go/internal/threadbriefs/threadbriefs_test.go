package threadbriefs

import (
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT);
CREATE TABLE thread_briefs (thread_id TEXT PRIMARY KEY, brief TEXT NOT NULL, content_hash TEXT NOT NULL, material_len INTEGER NOT NULL DEFAULT 0, user_turns INTEGER NOT NULL DEFAULT 0, model TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE thread_brief_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE project_suggestions (id TEXT PRIMARY KEY, kind TEXT NOT NULL, workspace_id TEXT, thread_ids TEXT NOT NULL DEFAULT '[]', draft TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open', signature TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
`

func setup(t *testing.T) (*sql.DB, *router.Registry) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	(&Service{DB: func() *sql.DB { return db }}).Register(reg)
	return db, reg
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

const defaults = `{"enabled":true,"autoTodo":true,"projectSuggestions":true,"minUserTurns":2,"minNewChars":400,"cluster":{"threads":3,"spread":2}}`

func TestConfig(t *testing.T) {
	db, reg := setup(t)
	got := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/thread-briefs/config", "", 200)))
	if want := `{"config":` + defaults + `,"defaults":` + defaults + `,"enabledAt":null}`; got != want {
		t.Fatalf("got %s", got)
	}
	exec(t, db, `INSERT INTO app_settings (id, settings_data) VALUES ('default', ?)`,
		`{"threadBrief":{"autoTodo":"no","enabled":false,"minUserTurns":7.5,"minNewChars":-5,"cluster":{"threads":null,"spread":{}}}}`)
	exec(t, db, `INSERT INTO thread_brief_meta VALUES ('enabledAt', '2026-01-01T00:00:00.000Z')`)
	got = string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/thread-briefs/config", "", 200)))
	want := `{"config":{"enabled":false,"autoTodo":true,"projectSuggestions":true,"minUserTurns":8,"minNewChars":0,"cluster":{"threads":2,"spread":2}},"defaults":` + defaults + `,"enabledAt":"2026-01-01T00:00:00.000Z"}`
	if got != want {
		t.Fatalf("got %s", got)
	}
	exec(t, db, `UPDATE app_settings SET settings_data = '{"threadBrief":{"minUserTurns":"3"}}'`)
	if _, err := routetest.Do(t, reg, "GET", "/api/thread-briefs/config", ""); err != httpx.ErrDefer {
		t.Fatalf("string number: %v", err)
	}
	exec(t, db, `UPDATE app_settings SET settings_data = 'nope'`)
	if c := routetest.Obj(t, reg, "GET", "/api/thread-briefs/config", "", 200); string(jsonx.Marshal(c.Val("config"))) != defaults {
		t.Fatalf("unparsable settings: %s", jsonx.Marshal(c))
	}
}

func TestJSRound(t *testing.T) {
	for in, want := range map[float64]float64{2.5: 3, -2.5: -2, 0.49999999999999994: 0, 7.4: 7} {
		if got := jsRound(in); got != want {
			t.Errorf("jsRound(%v) = %v", in, got)
		}
	}
}

func TestParseBrief(t *testing.T) {
	for raw, want := range map[string]string{
		"":             "null",
		"no json":      "null",
		`{"goal":"x"}`: "null",
		"```json\n{\"topic\":\"  T \",\"objects\":[\"a\",\" \",3,\"b\"],\"followUp\":{\"what\":\"w\"}}\n```": `{"topic":"T","goal":"","objects":["a","b"],"conclusions":[],"followUp":null}`,
		`x {"topic":"T","followUp":{"what":"w","quote":"q"}} y`:                                              `{"topic":"T","goal":"","objects":[],"conclusions":[],"followUp":{"what":"w","quote":"q"}}`,
		" {\"topic\":\"　T \"}": `{"topic":"T","goal":"","objects":[],"conclusions":[],"followUp":null}`,
	} {
		b, err := parseBrief(raw)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if got := string(jsonx.Marshal(b)); got != want {
			t.Errorf("parseBrief(%q) = %s, want %s", raw, got, want)
		}
	}
	if _, err := parseBrief(`{"topic":"\ud800"}`); err != httpx.ErrDefer {
		t.Fatalf("lone surrogate: %v", err)
	}
}

func TestBriefAndSuggestions(t *testing.T) {
	db, reg := setup(t)
	if got := jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/thread-briefs/t1", "", 200)); string(got) != `{"brief":null,"updatedAt":null}` {
		t.Fatalf("missing brief: %s", got)
	}
	exec(t, db, `INSERT INTO thread_briefs VALUES ('t1', '{"topic":"T"}', 'h', 0, 0, NULL, 'c', 'u')`)
	if got := jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/thread-briefs/t1", "", 200)); string(got) != `{"brief":{"topic":"T","goal":"","objects":[],"conclusions":[],"followUp":null},"updatedAt":"u"}` {
		t.Fatalf("brief: %s", got)
	}

	exec(t, db, `INSERT INTO project_suggestions VALUES ('s1', 'link', 'w', '["a"]', '{"name":"n"}', 'r', 'open', 'sig', 'c1', 'u1')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('s2', 'other', NULL, 'bad', 'bad', '', 'open', 'sig2', 'c2', 'u2')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('s3', 'create', NULL, '[]', '{}', '', 'dismissed', 'sig3', 'c3', 'u3')`)
	got := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/project-suggestions", "", 200)))
	want := `{"suggestions":[` +
		`{"id":"s2","kind":"create","workspaceId":null,"threadIds":[],"draft":{"name":"","brief":"","focus":"","threads":[],"conclusions":[],"location":""},"reason":"","status":"open","createdAt":"c2","updatedAt":"u2"},` +
		`{"id":"s1","kind":"link","workspaceId":"w","threadIds":["a"],"draft":{"name":"n"},"reason":"r","status":"open","createdAt":"c1","updatedAt":"u1"}]}`
	if got != want {
		t.Fatalf("list: %s", got)
	}
	if o := routetest.Obj(t, reg, "GET", "/api/project-suggestions/s3", "", 200); o.Val("status") != "dismissed" {
		t.Fatalf("one: %s", jsonx.Marshal(o))
	}
	if o := routetest.Obj(t, reg, "GET", "/api/project-suggestions/zz", "", 404); o.Val("error") != "not found" {
		t.Fatalf("404: %s", jsonx.Marshal(o))
	}
}
