package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const migSchema = `
CREATE TABLE usage_migration_status (id INTEGER PRIMARY KEY CHECK (id = 1), status TEXT NOT NULL DEFAULT 'pending', total_count INTEGER DEFAULT 0, migrated_count INTEGER DEFAULT 0, last_migrated_id TEXT, started_at TEXT, completed_at TEXT, error_message TEXT);
CREATE TABLE usage_records (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, model TEXT, provider_id TEXT, date TEXT NOT NULL,
  input_tokens INTEGER DEFAULT 0, output_tokens INTEGER DEFAULT 0, cached_input_tokens INTEGER DEFAULT 0, cache_write_input_tokens INTEGER DEFAULT 0,
  reasoning_tokens INTEGER DEFAULT 0, total_tokens INTEGER DEFAULT 0, timestamp TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, model TEXT);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, timestamp TEXT, metadata TEXT);
`

type syncLog struct {
	mu  sync.Mutex
	out []string
}

func (l *syncLog) add(_ context.Context, typ string, data any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	o, _ := jsonx.AsObject(data)
	c := o.Clone()
	c.Delete("startedAt")
	c.Delete("completedAt")
	l.out = append(l.out, typ+" "+jsonx.MarshalString(c))
	return nil
}

func (l *syncLog) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := strings.Join(l.out, "\n")
	l.out = nil
	return s
}

func migDB(t *testing.T) *sql.DB {
	t.Helper()
	db := routetest.DB(t, migSchema)
	ex := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ex(`INSERT INTO chat_threads VALUES ('t1', 'p1:m1'), ('t2', NULL), ('t3', 'bare')`)
	msg := func(id, th, ts, meta string) { ex(`INSERT INTO chat_messages VALUES (?, ?, ?, ?)`, id, th, ts, meta) }
	msg("a", "t1", "2026-11-01T10:00:00.000Z", `{"usage":{"inputTokens":10,"outputTokens":5,"cachedInputTokens":2,"reasoningTokens":1}}`)
	msg("b", "t1", "2026-11-02T10:00:00.000Z", `{"usage":{"inputTokens":"7","outputTokens":3}}`) // "7" + 3 = "73"
	msg("c", "t2", "2026-11-03", `{"usage":{"totalTokens":99,"cacheWriteInputTokens":4}}`)
	msg("d", "t3", "2026-11-04T00:00:00Z", `{"usage":5}`)
	msg("e", "gone", "2026-11-05T00:00:00Z", `{"usage":{"inputTokens":1}}`) // no thread: counted, never copied
	msg("f", "t1", "2026-11-06T00:00:00Z", `{"other":1}`)
	msg("g", "t1", "2026-11-07T00:00:00Z", `{"usage":null}`)
	ex(`INSERT INTO usage_records (id, message_id, thread_id, date, input_tokens, timestamp, created_at) VALUES ('usage_a', 'a', 't1', 'x', 1234, 'x', 'x')`)
	return db
}

func newMig(db *sql.DB, l *syncLog) *Migrator {
	return &Migrator{DB: func() *sql.DB { return db }, ThreadSync: l.add, BatchSize: 2, StartDelay: time.Millisecond,
		Now: func() time.Time { return time.Date(2026, 11, 12, 1, 2, 3, 4e6, time.UTC) }}
}

func records(t *testing.T, db *sql.DB) string {
	t.Helper()
	rs, err := db.Query(`SELECT id, message_id, thread_id, quote(model), quote(provider_id), date, input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, quote(total_tokens), timestamp, created_at FROM usage_records ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		v := make([]any, 14)
		p := make([]any, 14)
		for i := range v {
			p[i] = &v[i]
		}
		rs.Scan(p...)
		out = append(out, strings.TrimSpace(fmt.Sprintln(v...)))
	}
	return strings.Join(out, "\n")
}

func statusRow(t *testing.T, db *sql.DB) string {
	var a, b, c, d, e, f, g any
	db.QueryRow(`SELECT status, total_count, migrated_count, last_migrated_id, started_at, completed_at, error_message FROM usage_migration_status`).Scan(&a, &b, &c, &d, &e, &f, &g)
	return strings.TrimSpace(fmt.Sprintln(a, b, c, d, e, f, g))
}

func TestB55Migration(t *testing.T) {
	db := migDB(t)
	l := &syncLog{}
	m := newMig(db, l)
	reg := router.New("")
	m.Register(reg)

	if _, err := routetest.Do(t, reg, "POST", "/api/usage/start-migration", "{"); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bad body: %v", err)
	}
	rec, err := routetest.Do(t, reg, "POST", "/api/usage/start-migration", "")
	if err != nil || rec.Body.String() != `{"success":true,"message":"Migration started"}` {
		t.Fatalf("start: %v %s", err, rec.Body)
	}
	m.Wait()
	if got, want := records(t, db), strings.Join([]string{
		"usage_a a t1 NULL NULL x 1234 0 0 0 0 0 x x", // already there: INSERT OR IGNORE
		"usage_b b t1 'p1:m1' 'p1' 2026-11-02 7 3 0 0 0 73 2026-11-02T10:00:00.000Z 2026-11-12T01:02:03.004Z",
		"usage_c c t2 NULL NULL 2026-11-03 0 0 0 4 0 99 2026-11-03 2026-11-12T01:02:03.004Z",
		"usage_d d t3 'bare' NULL 2026-11-04 0 0 0 0 0 0 2026-11-04T00:00:00Z 2026-11-12T01:02:03.004Z",
	}, "\n"); got != want {
		t.Fatalf("records\n%s\nwant\n%s", got, want)
	}
	if got := statusRow(t, db); got != "completed 5 4 d 2026-11-12T01:02:03.004Z 2026-11-12T01:02:03.004Z <nil>" {
		t.Fatalf("status %s", got)
	}
	if got, want := l.take(), strings.Join([]string{
		`usage_migration_progress {"status":"running","progress":0,"total":5,"percentage":0,"error":null}`,
		`usage_migration_progress {"status":"running","progress":2,"total":5,"percentage":40,"error":null}`,
		`usage_migration_progress {"status":"running","progress":4,"total":5,"percentage":80,"error":null}`,
		`usage_migration_progress {"status":"completed","progress":4,"total":5,"percentage":80,"error":null}`,
	}, "\n"); got != want {
		t.Fatalf("broadcasts\n%s\nwant\n%s", got, want)
	}

	// Completed: a new start does nothing.
	rec, _ = routetest.Do(t, reg, "POST", "/api/usage/start-migration", "")
	m.Wait()
	if rec.Body.String() != `{"success":true,"message":"Migration started"}` || l.take() != "" {
		t.Fatalf("again %s", rec.Body)
	}

	// Running: the route says so.
	m.mu.Lock()
	m.running = true
	m.mu.Unlock()
	rec, _ = routetest.Do(t, reg, "POST", "/api/usage/start-migration", "")
	if rec.Body.String() != `{"success":true,"message":"Migration already running"}` {
		t.Fatalf("running %s", rec.Body)
	}
	m.mu.Lock()
	m.running = false
	m.mu.Unlock()
}

func TestB55MigrationStartupAndErrors(t *testing.T) {
	// No status row and nothing to copy: completed at startup.
	db := routetest.DB(t, migSchema)
	l := &syncLog{}
	m := newMig(db, l)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Run(ctx, nil)
	if got := statusRow(t, db); got != "completed 0 0 <nil> 2026-11-12T01:02:03.004Z 2026-11-12T01:02:03.004Z <nil>" {
		t.Fatalf("empty %s", got)
	}
	if got := l.take(); got != `usage_migration_progress {"status":"running","progress":0,"total":0,"percentage":0,"error":null}`+"\n"+
		`usage_migration_progress {"status":"completed","progress":0,"total":0,"percentage":0,"error":null}` {
		t.Fatalf("empty broadcasts %s", got)
	}

	// A value better-sqlite3 cannot bind fails the batch, which rolls back.
	db = migDB(t)
	db.Exec(`UPDATE chat_messages SET metadata = '{"usage":{"inputTokens":true}}' WHERE id = 'd'`)
	m = newMig(db, l)
	m.Run(ctx, nil)
	if got := statusRow(t, db); got != "failed 5 2 b 2026-11-12T01:02:03.004Z <nil> SQLite3 can only bind numbers, strings, bigints, buffers, and null" {
		t.Fatalf("bind %s", got)
	}
	if got := records(t, db); strings.Contains(got, "usage_c") || !strings.Contains(got, "usage_b") {
		t.Fatalf("rolled back %s", got)
	}
	if got := l.take(); !strings.HasSuffix(got, `{"status":"failed","progress":2,"total":5,"percentage":40,"error":"SQLite3 can only bind numbers, strings, bigints, buffers, and null"}`) {
		t.Fatalf("failed broadcast %s", got)
	}

	// Malformed JSON fails the count: SQLite's own message.
	db.Exec(`UPDATE chat_messages SET metadata = '{"usage":' WHERE id = 'd'`)
	m.Run(ctx, nil)
	if got := statusRow(t, db); got != "failed 5 2 b 2026-11-12T01:02:03.004Z <nil> malformed JSON" {
		t.Fatalf("malformed %s", got)
	}
	if got := errText(errors.New("plain")); got != "plain" {
		t.Fatal(got)
	}
}
