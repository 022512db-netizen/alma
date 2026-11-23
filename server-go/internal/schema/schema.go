// Package schema creates and migrates chat_threads.db the way Node's
// DatabaseService.initialize() does (electron/database-sqlite.ts:
// createTables() and ensureGalleryCacheReady()), so the Go server can open
// the database before the Node child starts (G18b).
//
// Every DDL statement and every SQL-only migration is mirrored in the same
// order (tables.go). Node's JavaScript data migrations are mirrored where
// their outcome is exact without the JavaScript (an empty input: Node only
// records the migration; the FTS index; the AiHubMix base URL). Where data
// would need the JavaScript, the step is left undone and Result.Pending
// names it: Node's own run of createTables(), which still follows, does it,
// and the caller keeps the old order (Go opens the database after Node is
// ready). Node's run on a database Go migrated is a no-op: every statement
// is IF NOT EXISTS, a caught ALTER, or a migration Go recorded.
//
// ALMA_NODE_GEN_SCHEMA=1 (or ALMA_NODE_GEN_OWNER / _REGISTRY) turns this
// off: Go opens the database only after Node created it, as before.
package schema

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/store"
)

// InGo reports whether Go creates and migrates the database before Node.
func InGo() bool {
	return os.Getenv("ALMA_NODE_GEN_SCHEMA") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// Result is what a Migrate left to Node.
type Result struct {
	// Pending lists the data steps Go could not do exactly (Node's next
	// createTables() does them). Empty: the database is as Node would
	// leave it.
	Pending []string
	// New is true when Go created the file.
	New bool
}

// Migrate opens the database at path on its own connection, creates and
// migrates it, and closes it.
func Migrate(ctx context.Context, path string) (Result, error) {
	var res Result
	// On a first launch the data directory does not exist yet.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return res, err
	}
	st, err := os.Stat(path)
	res.New = err != nil || st.Size() == 0
	if res.New {
		if err := store.CreateIncremental(path); err != nil {
			return res, err
		}
	}
	db, err := store.Open(path)
	if err != nil {
		return res, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	m := &migrator{ctx: ctx, conn: conn}
	err = m.run(func() {
		// initialize()'s pragmas: auto_vacuum was set on the new file
		// (store.CreateIncremental), the rest are the DSN's or below.
		m.must(`PRAGMA foreign_keys = ON`)
		m.createTables()
		m.ensureGalleryCacheReady()
		m.createMemoryTables()
	})
	res.Pending = m.pending
	return res, err
}

// migErr carries a statement's failure through the panics that stand in
// for Node's exceptions (must throws, try catches).
type migErr struct{ err error }

type migrator struct {
	ctx     context.Context
	conn    *sql.Conn
	pending []string
}

func (m *migrator) run(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(migErr)
			if !ok {
				panic(r)
			}
			err = e.err
		}
	}()
	f()
	return nil
}

// must is this.sqlite.exec / prepare().run: a failure throws.
func (m *migrator) must(q string, args ...any) {
	if _, err := m.conn.ExecContext(m.ctx, q, args...); err != nil {
		panic(migErr{fmt.Errorf("%w: %s", err, firstLine(q))})
	}
}

// try is try { f } catch {}.
func (m *migrator) try(f func()) { m.tryCatch(f, nil) }

// tryCatch is try { f } catch { onErr }.
func (m *migrator) tryCatch(f func(), onErr func()) {
	if err := m.run(f); err != nil && onErr != nil {
		onErr()
	}
}

// strings is prepare(q).all(), first column; NULL reads "".
func (m *migrator) strings(q string, args ...any) []string {
	rows, err := m.conn.QueryContext(m.ctx, q, args...)
	if err != nil {
		panic(migErr{err})
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			panic(migErr{err})
		}
		out = append(out, v.String)
	}
	if err := rows.Err(); err != nil {
		panic(migErr{err})
	}
	return out
}

func (m *migrator) count(q string, args ...any) int64 {
	var n int64
	if err := m.conn.QueryRowContext(m.ctx, q, args...).Scan(&n); err != nil {
		panic(migErr{err})
	}
	return n
}

// columnNames is PRAGMA table_info('<table>') names, in order.
func (m *migrator) columnNames(table string) []string {
	rows, err := m.conn.QueryContext(m.ctx, "PRAGMA table_info('"+table+"')")
	if err != nil {
		panic(migErr{err})
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			panic(migErr{err})
		}
		out = append(out, fmt.Sprint(vals[1]))
	}
	return out
}

func (m *migrator) columns(table string) (int, map[string]bool) {
	names := m.columnNames(table)
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return len(names), set
}

func (m *migrator) log(s string) { log.Printf("[schema] %s", s) }

func (m *migrator) leave(step string) {
	m.pending = append(m.pending, step)
	m.log("left to Node: " + step)
}

// hasMigrationRun / markMigrationComplete.
func (m *migrator) hasMigrationRun(name string) (ran bool) {
	m.try(func() { ran = len(m.strings(`SELECT 1 FROM migrations WHERE name = ?`, name)) > 0 })
	return ran
}

func (m *migrator) markMigrationComplete(name string) {
	m.tryCatch(func() {
		m.must(`INSERT OR REPLACE INTO migrations (name, executed_at) VALUES (?, ?)`, name, jsISO(time.Now()))
	}, func() { m.log("Failed to mark migration " + name + " as complete") })
}

// jsISO is Date.prototype.toISOString.
func jsISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func firstLine(q string) string {
	q = strings.TrimSpace(q)
	if i := strings.IndexByte(q, '\n'); i >= 0 {
		q = q[:i]
	}
	return q
}

var errCheck = errors.New("CHECK constraint failed")
