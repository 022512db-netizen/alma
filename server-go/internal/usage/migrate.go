package usage

// The usage migration (B55): POST /api/usage/start-migration and the
// startup run, Node's runUsageMigration. It copies metadata.usage of every
// chat message into usage_records, 500 messages a batch, writing its
// progress to the usage_migration_status row and broadcasting
// usage_migration_progress on /ws/threads after each step.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// MigrationGroup is the migration's kill-switch name: when it is enabled the
// Go server runs the migration and Node's worker stays idle.
const MigrationGroup = "usagemigration"

// Migrator is Node's usageMigrationRunning flag and runUsageMigration.
type Migrator struct {
	DB         func() *sql.DB
	ThreadSync func(ctx context.Context, typ string, data any) error
	Now        func() time.Time
	StartDelay time.Duration // startBackgroundUsageMigrationIfNeeded's 2 s
	BatchSize  int

	mu      sync.Mutex
	running bool
	ctx     context.Context
	wg      sync.WaitGroup
}

func (m *Migrator) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Migrator) batch() int {
	if m.BatchSize > 0 {
		return m.BatchSize
	}
	return 500
}

func (m *Migrator) base() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

// Register adds POST /api/usage/start-migration.
func (m *Migrator) Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/usage/start-migration", MigrationGroup, true, m.route)
}

func (m *Migrator) route(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if over || (len(body) > 0 && strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "json")) {
		if _, ok := httpx.JSONBody(r, body, false); over || !ok {
			return httpx.ErrDefer // express.json's own answers
		}
	}
	db := m.DB()
	if db == nil {
		return httpx.ErrDefer
	}
	m.mu.Lock()
	running := m.running
	m.mu.Unlock()
	if running {
		httpx.Send(w, r, 200, "application/json; charset=utf-8", []byte(`{"success":true,"message":"Migration already running"}`))
		return nil
	}
	// Node runs the migration up to its first yield (after the first batch)
	// before it answers.
	if rest := m.begin(m.base(), db); rest != nil {
		m.wg.Add(1)
		go func() { defer m.wg.Done(); rest() }()
	}
	httpx.Send(w, r, 200, "application/json; charset=utf-8", []byte(`{"success":true,"message":"Migration started"}`))
	return nil
}

// Run is startBackgroundUsageMigrationIfNeeded: once ready, a migration
// that has not completed starts after StartDelay. Run returns when ctx ends.
func (m *Migrator) Run(ctx context.Context, ready func(context.Context) error) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	if ready != nil && ready(ctx) != nil {
		return
	}
	db := m.DB()
	if db == nil {
		return
	}
	if done, err := complete(ctx, db); err != nil {
		log.Printf("[UsageMigration] Auto-start failed: %v", err)
		return
	} else if done {
		log.Printf("[UsageMigration] Already completed, skipping")
		return
	}
	delay := m.StartDelay
	if delay == 0 {
		delay = 2 * time.Second
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}
	m.wg.Add(1)
	defer m.wg.Done()
	if rest := m.begin(ctx, db); rest != nil {
		rest()
	}
}

// Wait waits for a migration in flight (which stops at its next batch once
// Run's ctx ends).
func (m *Migrator) Wait() { m.wg.Wait() }

func complete(ctx context.Context, db *sql.DB) (bool, error) {
	var st any
	err := db.QueryRowContext(ctx, `SELECT status FROM usage_migration_status WHERE id = 1`).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return st == "completed", err
}

// begin runs runUsageMigration's synchronous part: the checks, the running
// status and the first batch. It returns the rest of the run, or nil when
// the run already ended.
func (m *Migrator) begin(ctx context.Context, db *sql.DB) func() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil
	}
	if done, err := complete(ctx, db); err != nil || done {
		m.mu.Unlock()
		if err != nil {
			log.Printf("[UsageMigration] Background migration failed: %v", err)
		} else {
			log.Printf("[UsageMigration] Already completed")
		}
		return nil
	}
	m.running = true
	m.mu.Unlock()

	r := &run{m: m, ctx: ctx, db: db}
	if !r.step(r.start) {
		r.finish()
		return nil
	}
	return func() {
		defer r.finish()
		for r.more {
			if ctx.Err() != nil {
				return // shutting down: the status stays running, as when Node quits
			}
			if !r.step(r.next) {
				return
			}
		}
	}
}

type run struct {
	m        *Migrator
	ctx      context.Context
	db       *sql.DB
	lastID   *string
	migrated int
	more     bool
}

func (r *run) finish() {
	r.m.mu.Lock()
	r.m.running = false
	r.m.mu.Unlock()
}

// step runs fn; an error marks the migration failed (Node's catch).
func (r *run) step(fn func() error) bool {
	if err := fn(); err != nil {
		log.Printf("[UsageMigration] Error during migration: %v", err)
		if err := r.update(map[string]any{"status": "failed", "error_message": errText(err)}); err == nil {
			r.broadcast()
		}
		return false
	}
	return r.more
}

func (r *run) iso() string { return r.m.now().UTC().Format("2006-01-02T15:04:05.000Z") }

func (r *run) start() error {
	log.Printf("[UsageMigration] Starting background migration in Go (B55)...")
	var total int64
	if err := r.db.QueryRowContext(r.ctx, `SELECT COUNT(*) FROM chat_messages WHERE json_extract(metadata, '$.usage') IS NOT NULL`).Scan(&total); err != nil {
		return err
	}
	if err := r.update(map[string]any{"status": "running", "total_count": total, "migrated_count": 0, "started_at": r.iso(), "error_message": nil}); err != nil {
		return err
	}
	r.broadcast()
	if total == 0 {
		if err := r.update(map[string]any{"status": "completed", "completed_at": r.iso()}); err != nil {
			return err
		}
		r.broadcast()
		log.Printf("[UsageMigration] No messages to migrate, marked as completed")
		return nil
	}
	r.more = true
	return r.next()
}

// next is one loop turn: a batch, or the completion when none is left.
func (r *run) next() error {
	rows, err := r.fetch()
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		r.more = false
		if err := r.update(map[string]any{"status": "completed", "migrated_count": r.migrated, "completed_at": r.iso()}); err != nil {
			return err
		}
		r.broadcast()
		log.Printf("[UsageMigration] Completed. Migrated %d records.", r.migrated)
		return nil
	}
	if err := r.insert(rows); err != nil {
		return err
	}
	last := rows[len(rows)-1].id
	r.lastID = &last
	r.migrated += len(rows)
	if err := r.update(map[string]any{"migrated_count": r.migrated, "last_migrated_id": last}); err != nil {
		return err
	}
	r.broadcast()
	return nil
}

type migRow struct {
	id, thread string
	model      any
	timestamp  any
	usage      any
}

// fetch is getNextBatchToMigrate: the rows, then JSON.parse of each.
func (r *run) fetch() ([]migRow, error) {
	q := `SELECT m.id, m.thread_id, t.model, m.timestamp, m.metadata
		FROM chat_messages m JOIN chat_threads t ON m.thread_id = t.id
		WHERE json_extract(m.metadata, '$.usage') IS NOT NULL`
	args := []any{}
	if r.lastID != nil && *r.lastID != "" {
		q += ` AND m.id > ?`
		args = append(args, *r.lastID)
	}
	q += ` ORDER BY m.id ASC LIMIT ?`
	args = append(args, r.m.batch())
	rs, err := r.db.QueryContext(r.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	type raw struct {
		id, thread, model, ts, meta any
	}
	var raws []raw
	for rs.Next() {
		var x raw
		if err := rs.Scan(&x.id, &x.thread, &x.model, &x.ts, &x.meta); err != nil {
			return nil, err
		}
		raws = append(raws, x)
	}
	if err := rs.Err(); err != nil {
		return nil, err
	}
	out := make([]migRow, 0, len(raws))
	for _, x := range raws {
		meta, err := jsonx.Parse([]byte(jsonx.ToString(x.meta)))
		if err != nil {
			return nil, errors.New("Unexpected token in JSON") // JSON.parse of a JSON5 text SQLite read
		}
		var usage any
		if o, ok := jsonx.AsObject(meta); ok {
			usage = o.Val("usage")
		}
		out = append(out, migRow{id: jsonx.ToString(x.id), thread: jsonx.ToString(x.thread), model: x.model, timestamp: x.ts, usage: usage})
	}
	return out, nil
}

// insert is insertUsageRecordsBatch: one transaction, INSERT OR IGNORE.
func (r *run) insert(rows []migRow) error {
	now := r.iso()
	type rec struct{ args []any }
	recs := make([]rec, 0, len(rows))
	for _, row := range rows {
		var provider any
		switch m := row.model.(type) {
		case nil:
		case string:
			if strings.Contains(m, ":") {
				provider = strings.SplitN(m, ":", 2)[0]
			}
		default:
			return errors.New("row.model?.includes is not a function")
		}
		ts, ok := row.timestamp.(string)
		if !ok {
			if row.timestamp == nil {
				return errors.New("Cannot read properties of null (reading 'split')")
			}
			return errors.New("row.timestamp.split is not a function")
		}
		date, _, _ := strings.Cut(ts, "T")
		u, _ := jsonx.AsObject(row.usage) // usage || {}; a string or number has no fields
		field := func(k string) any {
			if u == nil {
				return 0.0
			}
			if v := u.Val(k); v != nil {
				return v
			}
			return 0.0
		}
		in, out := field("inputTokens"), field("outputTokens")
		var total any
		if u != nil && u.Val("totalTokens") != nil {
			total = u.Val("totalTokens")
		} else {
			total = jsAdd(in, out)
		}
		args := []any{"usage_" + row.id, row.id, row.thread, row.model, provider, date,
			in, out, field("cachedInputTokens"), field("cacheWriteInputTokens"), field("reasoningTokens"), total, ts, now}
		for _, a := range args {
			switch a.(type) {
			case nil, string, float64:
			default:
				return errors.New("SQLite3 can only bind numbers, strings, bigints, buffers, and null")
			}
		}
		recs = append(recs, rec{args})
	}
	tx, err := r.db.BeginTx(r.ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(r.ctx, `INSERT OR IGNORE INTO usage_records (
		id, message_id, thread_id, model, provider_id, date,
		input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens,
		reasoning_tokens, total_tokens, timestamp, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, rc := range recs {
		if _, err := st.ExecContext(r.ctx, rc.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// jsAdd is JS a + b over JSON values: numbers add, anything else joins as
// strings.
func jsAdd(a, b any) any {
	x, ok1 := a.(float64)
	y, ok2 := b.(float64)
	if ok1 && ok2 {
		return x + y
	}
	_, s1 := a.(string)
	_, s2 := b.(string)
	_, o1 := a.(*jsonx.Object)
	_, o2 := b.(*jsonx.Object)
	_, l1 := a.([]any)
	_, l2 := b.([]any)
	if s1 || s2 || o1 || o2 || l1 || l2 {
		return jsonx.ToString(a) + jsonx.ToString(b)
	}
	return jsonx.ToNumber(a) + jsonx.ToNumber(b)
}

// update is updateMigrationStatus: the row is created first when missing.
func (r *run) update(set map[string]any) error {
	if _, err := r.db.ExecContext(r.ctx, `INSERT INTO usage_migration_status (id, status, total_count, migrated_count)
		SELECT 1, 'pending', 0, 0 WHERE NOT EXISTS (SELECT 1 FROM usage_migration_status WHERE id = 1)`); err != nil {
		return err
	}
	cols := []string{"status", "total_count", "migrated_count", "last_migrated_id", "started_at", "completed_at", "error_message"}
	var parts []string
	var args []any
	for _, c := range cols {
		if v, ok := set[c]; ok {
			parts = append(parts, `"`+c+`" = ?`)
			args = append(args, v)
		}
	}
	_, err := r.db.ExecContext(r.ctx, `UPDATE usage_migration_status SET `+strings.Join(parts, ", ")+` WHERE id = 1`, args...)
	return err
}

// broadcast is broadcastMigrationProgress: the status row as
// usage_migration_progress (nothing when the row cannot be read).
func (r *run) broadcast() {
	if r.m.ThreadSync == nil {
		return
	}
	st, err := Status(r.db)
	if err != nil {
		return
	}
	if err := r.m.ThreadSync(context.WithoutCancel(r.ctx), "usage_migration_progress", st); err != nil {
		log.Printf("[UsageMigration] broadcast: %v", err)
	}
}

// errText is better-sqlite3's message for a driver error (sqlite3_errmsg),
// or the error's own text.
func errText(err error) string {
	s := err.Error()
	if rest, ok := strings.CutPrefix(s, "sqlite3: "); ok {
		if _, msg, ok := strings.Cut(rest, ": "); ok {
			return msg
		}
		return rest
	}
	return s
}
