package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The scans handlers do into *any must see what better-sqlite3 hands Node.
func TestDriverScansLikeBetterSqlite3(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE p (id TEXT PRIMARY KEY, enabled BOOLEAN NOT NULL DEFAULT 1, at TEXT, x)`); err != nil {
		t.Fatal(err)
	}
	const ts = "2026-11-08T01:02:03.456Z"
	if _, err := db.Exec(`INSERT INTO p (id, enabled, at, x) VALUES ('a', 0, ?, ?), ('b', 1, ?, ?)`, ts, ts, ts, ts); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT enabled, at, x, at || '' FROM p ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := []int64{0, 1}
	for i := 0; rows.Next(); i++ {
		var enabled, at, x, expr any
		if err := rows.Scan(&enabled, &at, &x, &expr); err != nil {
			t.Fatal(err)
		}
		if enabled != want[i] {
			t.Fatalf("enabled = %#v, want int64 %d", enabled, want[i])
		}
		for _, v := range []any{at, x, expr} {
			if v != ts {
				t.Fatalf("timestamp scanned as %#v (%T)", v, v)
			}
		}
	}
	// A BOOLEAN still scans into a bool.
	var b bool
	if err := db.QueryRow(`SELECT enabled FROM p WHERE id = 'b'`).Scan(&b); err != nil || !b {
		t.Fatalf("bool scan = %v %v", b, err)
	}
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q %v", mode, err)
	}
	var cache int
	if err := db.QueryRow(`PRAGMA cache_size`).Scan(&cache); err != nil || cache != -CacheKiB {
		t.Fatalf("cache_size = %d %v", cache, err)
	}
	var busy int
	if err := db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil || busy != 5000 {
		t.Fatalf("busy_timeout = %d %v", busy, err)
	}
}

// DSN escapes what a file: URI would otherwise read as a query, fragment
// or escape.
func TestDSNOddPath(t *testing.T) {
	name := "a%20b#d"
	if runtime.GOOS != "windows" { // no ? in a Windows file name
		name += "?c"
	}
	dir := filepath.Join(t.TempDir(), "Application Support", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, DBFile)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE t (x)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database not at %s: %v", path, err)
	}
}

// Node's messages_fts (database-sqlite.ts) is an fts5 table; the Go server
// searches it and deletes from it.
func TestDriverHasFTS5(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`,
		`INSERT INTO messages_fts(message_id, thread_id, content) VALUES ('t--a', 't', 'Hello there world'), ('t--b', 't', 'nothing')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := db.QueryRow(`SELECT message_id FROM messages_fts WHERE messages_fts MATCH '"hello" "world"' ORDER BY rank`).Scan(&id); err != nil || id != "t--a" {
		t.Fatalf("match = %q %v", id, err)
	}
}

func TestWithScanCache(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // the pool's next query meets the same connection
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var inside int
	if err := WithScanCache(tx, func() error {
		return tx.QueryRow(`PRAGMA cache_size`).Scan(&inside)
	}); err != nil || inside != -ScanCacheKiB {
		t.Fatalf("inside = %d %v", inside, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := db.QueryRow(`PRAGMA cache_size`).Scan(&after); err != nil || after != -CacheKiB {
		t.Fatalf("after = %d %v", after, err)
	}
}

func TestOpenReadOnlyAppliesCacheSizeAndLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFile)
	rw, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rw.Exec(`CREATE TABLE kv (k TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := rw.Close(); err != nil {
		t.Fatal(err)
	}

	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	var cache int
	if err := ro.QueryRow(`PRAGMA cache_size`).Scan(&cache); err != nil || cache != -CacheKiB {
		t.Fatalf("readonly cache_size = %d, err=%v, want %d", cache, err, -CacheKiB)
	}
	if got := ro.Stats().MaxOpenConnections; got != 2 {
		t.Fatalf("readonly MaxOpenConnections = %d, want 2", got)
	}
}
