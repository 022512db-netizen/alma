package startup

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

func TestWave6DeferredSnapshotStatsAndThreadTitleFts(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`PRAGMA foreign_keys = ON`)
	must(`CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT)`)
	must(`CREATE TABLE activity_sessions (id TEXT PRIMARY KEY)`)
	must(`CREATE TABLE activity_snapshots (
		id TEXT PRIMARY KEY,
		session_id TEXT NOT NULL REFERENCES activity_sessions(id) ON DELETE CASCADE,
		size_bytes INTEGER NOT NULL DEFAULT 0
	)`)
	must(`CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, text TEXT NOT NULL, created_at INTEGER NOT NULL, embedding BLOB)`)
	must(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT)`)

	must(`INSERT INTO activity_sessions VALUES ('s1'), ('s2')`)
	must(`INSERT INTO activity_snapshots VALUES ('a','s1',100), ('b','s1',250), ('c','s2',500)`)
	must(`INSERT INTO chat_threads VALUES ('t1','Deploy Omarchy Linux'), ('t2','Fix Relay Latency')`)

	ctx := context.Background()
	seeded, err := EnsureActivitySnapshotStats(ctx, db)
	if err != nil || !seeded {
		t.Fatalf("seed failed: seeded=%v err=%v", seeded, err)
	}
	getBytes := func() string {
		var v string
		if err := db.QueryRow(`SELECT value FROM fts_metadata WHERE key = 'activity_snapshots_total_bytes'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := getBytes(); got != "850" {
		t.Fatalf("initial total = %s, want 850", got)
	}
	// Idempotent second call
	if seeded2, err := EnsureActivitySnapshotStats(ctx, db); err != nil || seeded2 {
		t.Fatalf("second seed: seeded=%v err=%v", seeded2, err)
	}
	must(`INSERT INTO activity_snapshots VALUES ('d','s2',150)`)
	if got := getBytes(); got != "1000" {
		t.Fatalf("after insert = %s, want 1000", got)
	}
	must(`UPDATE activity_snapshots SET size_bytes = 50 WHERE id = 'd'`)
	if got := getBytes(); got != "900" {
		t.Fatalf("after update = %s, want 900", got)
	}
	must(`DELETE FROM activity_snapshots WHERE id = 'd'`)
	if got := getBytes(); got != "850" {
		t.Fatalf("after delete = %s, want 850", got)
	}
	// Cascade delete from parent session must also fire AFTER DELETE trigger.
	must(`DELETE FROM activity_sessions WHERE id = 's1'`)
	if got := getBytes(); got != "500" {
		t.Fatalf("after cascade delete = %s, want 500", got)
	}

	n, err := EnsureChatThreadsTitleFts(ctx, db)
	if err != nil || n != 2 {
		t.Fatalf("title fts: n=%d err=%v", n, err)
	}
	matchCount := func(q string) int {
		var c int
		if err := db.QueryRow(`SELECT COUNT(*) FROM chat_threads_title_fts WHERE chat_threads_title_fts MATCH ?`, `"`+q+`"`).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if matchCount("omarchy") != 1 {
		t.Fatalf("expected 1 match for omarchy")
	}
	must(`INSERT INTO chat_threads VALUES ('t3', 'Hyprland Scaling')`)
	if matchCount("hyprland") != 1 {
		t.Fatalf("expected trigger insert match for hyprland")
	}
	must(`UPDATE chat_threads SET title = 'Wayland Sharpness' WHERE id = 't3'`)
	if matchCount("hyprland") != 0 || matchCount("sharpness") != 1 {
		t.Fatalf("expected trigger update sync")
	}
	must(`DELETE FROM chat_threads WHERE id = 't3'`)
	if matchCount("sharpness") != 0 {
		t.Fatalf("expected trigger delete sync")
	}
}
