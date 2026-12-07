package recorder

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/schema"
	appstore "github.com/yetone/alma/server-go/internal/store"
)

func TestRotatorPrunesOcrFtsOrphans(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := appstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	cfg := defaultRotatorConfig(10 << 30)
	cfg.ocrFtsPruneBatch = 3
	cfg.maxOcrFtsPrunePerPass = 7
	idle := true
	rot := &rotator{cfg: cfg, isIdle: func() bool { return idle }}

	// No-op before ocr_fts_trigram is marked ready.
	n, err := rot.pruneOcrFtsOrphans(db)
	if err != nil || n != 0 {
		t.Fatalf("expected (0, nil) before ready, got (%d, %v)", n, err)
	}

	// Missing virtual table even if metadata flag is set must not block maintenance.
	must(`INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('ocr_fts_trigram', '1')`)
	n, err = rot.pruneOcrFtsOrphans(db)
	if err != nil || n != 0 {
		t.Fatalf("expected (0, nil) when virtual table missing, got (%d, %v)", n, err)
	}

	must(`CREATE VIRTUAL TABLE activity_ocr_fts USING fts5(frame_id UNINDEXED, text, tokenize='trigram')`)
	must(`INSERT INTO activity_sessions (id, started_at, created_at, updated_at) VALUES ('s1', 1, 1, 1)`)
	must(`INSERT INTO activity_snapshots (id, session_id, timestamp, file_path, created_at) VALUES ('p1', 's1', 1, '', 1)`)

	// Insert 2 live frames and 10 orphan FTS rows.
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("live-%d", i)
		txt := fmt.Sprintf("live kubernetes frame %d", i)
		must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES (?, 'p1', 's1', ?, 1)`, id, txt)
		must(`INSERT INTO activity_ocr_fts (frame_id, text) VALUES (?, ?)`, id, txt)
	}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("dead-%d", i)
		must(`INSERT INTO activity_ocr_fts (frame_id, text) VALUES (?, ?)`, id, fmt.Sprintf("orphan kubernetes frame %d", i))
	}

	// Non-idle yields immediately without pruning.
	idle = false
	n, err = rot.pruneOcrFtsOrphans(db)
	if err != nil || n != 0 {
		t.Fatalf("expected (0, nil) when not idle, got (%d, %v)", n, err)
	}

	// Idle pass stops at maxOcrFtsPrunePerPass (7 = 3 + 3 + 1).
	idle = true
	if err := rot.maintainEvents(db, 100*day); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_fts`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 5 { // 2 live + 3 remaining orphans
		t.Fatalf("expected 5 rows after capped pass, got %d", count)
	}

	// Second pass clears the remaining 3 orphans and preserves the 2 live rows.
	if err := rot.maintainEvents(db, 100*day); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_fts`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 live rows left, got %d", count)
	}
	var matched int
	if err := db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"kubernetes"'`).Scan(&matched); err != nil {
		t.Fatal(err)
	}
	if matched != 2 {
		t.Fatalf("expected 2 live MATCH rows, got %d", matched)
	}

	// Stop mid-pass when user becomes active after the first batch.
	for i := 0; i < 5; i++ {
		must(`INSERT INTO activity_ocr_fts (frame_id, text) VALUES (?, 'stale token value')`, fmt.Sprintf("more-%d", i))
	}
	checks := 0
	rot.isIdle = func() bool {
		checks++
		return checks == 1
	}
	n, err = rot.pruneOcrFtsOrphans(db)
	if err != nil || n != 3 {
		t.Fatalf("expected single batch of 3 before idle turned false, got (%d, %v)", n, err)
	}
}

func TestMaintainEventsPrunesOrphanOcrFramesAndStaleTurnContexts(t *testing.T) {
	db, err := appstore.Open(filepath.Join(t.TempDir(), "rot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`CREATE TABLE activity_events (id TEXT PRIMARY KEY, session_id TEXT, timestamp INTEGER, kind TEXT)`)
	must(`CREATE TABLE activity_snapshots (id TEXT PRIMARY KEY)`)
	must(`CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, snapshot_id TEXT, session_id TEXT, text TEXT, created_at INTEGER)`)
	must(`CREATE VIRTUAL TABLE activity_ocr_fts USING fts5(frame_id UNINDEXED, text, tokenize='trigram')`)
	must(`CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT)`)
	must(`INSERT INTO fts_metadata VALUES ('ocr_fts_trigram', '1')`)
	must(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, updated_at TEXT)`)
	must(`CREATE TABLE turn_contexts (message_id TEXT PRIMARY KEY, thread_id TEXT, memory TEXT, dynamic TEXT, created_at TEXT)`)

	must(`INSERT INTO activity_snapshots VALUES ('snap-live')`)
	must(`INSERT INTO activity_ocr_frames VALUES ('f-live', 'snap-live', 's1', 'live frame', 1)`)
	must(`INSERT INTO activity_ocr_frames VALUES ('f-orphan-1', 'snap-gone', 's1', 'orphan frame one', 1)`)
	must(`INSERT INTO activity_ocr_frames VALUES ('f-orphan-2', 'snap-gone', 's1', 'orphan frame two', 1)`)
	must(`INSERT INTO activity_ocr_fts (frame_id, text) VALUES ('f-live', 'live frame'), ('f-orphan-1', 'orphan frame one'), ('f-orphan-2', 'orphan frame two')`)

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	must(`INSERT INTO chat_threads VALUES ('t-fresh', '2026-12-01T00:00:00.000Z')`)
	must(`INSERT INTO chat_threads VALUES ('t-stale', '2026-11-01T00:00:00.000Z')`)
	must(`INSERT INTO turn_contexts VALUES ('m-fresh', 't-fresh', 'mem', 'dyn', '2026-12-01T00:00:00.000Z')`)
	must(`INSERT INTO turn_contexts VALUES ('m-stale', 't-stale', 'mem', 'dyn', '2026-11-01T00:00:00.000Z')`)
	must(`INSERT INTO turn_contexts VALUES ('m-orphan', 't-deleted', 'mem', 'dyn', '2026-12-06T00:00:00.000Z')`)

	cfg := defaultRotatorConfig(1e12)
	rot := &rotator{cfg: cfg, isIdle: func() bool { return true }}

	// Kill switch keeps turn_contexts intact while still pruning orphan OCR frames + their FTS rows.
	t.Setenv("ALMA_NO_TURN_CONTEXT_PRUNE", "1")
	if err := rot.maintainEvents(db, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	var frames, fts, tcs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_frames`).Scan(&frames)
	_ = db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_fts`).Scan(&fts)
	_ = db.QueryRow(`SELECT COUNT(*) FROM turn_contexts`).Scan(&tcs)
	if frames != 1 || fts != 1 || tcs != 3 {
		t.Fatalf("with kill switch expected frames=1 fts=1 tcs=3, got %d %d %d", frames, fts, tcs)
	}

	// Re-enabled: stale (>14d) and orphaned turn_contexts are pruned; fresh thread stays.
	t.Setenv("ALMA_NO_TURN_CONTEXT_PRUNE", "")
	if err := rot.maintainEvents(db, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM turn_contexts`).Scan(&tcs)
	if tcs != 1 {
		t.Fatalf("expected 1 fresh turn_context remaining, got %d", tcs)
	}
}
