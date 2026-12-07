package startup

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

func openMigratedDB(t *testing.T) *sql.DB {
	t.Helper()
	p := filepath.Join(t.TempDir(), store.DBFile)
	if _, err := schema.Migrate(context.Background(), p); err != nil {
		t.Fatalf("schema.Migrate: %v", err)
	}
	db, err := store.Open(p)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestEnsureMessagesFtsMapReapsOrphansAndDuplicates(t *testing.T) {
	ctx := context.Background()
	db := openMigratedDB(t)

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	must(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('t1', 'T1', '2026-01-01', '2026-01-01')`)
	must(`INSERT INTO chat_messages (id, thread_id, message, created_at, updated_at, timestamp) VALUES ('m1', 't1', '{}', '2026-01-01', '2026-01-01', 1)`)
	must(`INSERT INTO chat_messages (id, thread_id, message, created_at, updated_at, timestamp) VALUES ('m2', 't1', '{}', '2026-01-01', '2026-01-01', 2)`)

	// Insert duplicate FTS row for m1 (older + newer), single row for m2,
	// plus 620 dead orphan rows (> ftsOrphanReapBatch=500 to exercise chunking).
	must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m1', 't1', 'old m1 text')`)
	must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m1', 't1', 'new m1 text')`)
	must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m2', 't1', 'live m2 text')`)
	for i := 0; i < 620; i++ {
		must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES (?, 'dead-thread', 'orphan content')`, fmt.Sprintf("orphan-%d", i))
	}

	res, err := EnsureMessagesFtsMap(ctx, db)
	if err != nil {
		t.Fatalf("EnsureMessagesFtsMap: %v", err)
	}
	if res.Mapped != 2 {
		t.Fatalf("expected 2 mapped rows, got %d", res.Mapped)
	}
	if res.OrphansReaped != 621 {
		t.Fatalf("expected 621 reaped rows (620 orphans + 1 old dup), got %d", res.OrphansReaped)
	}

	var ftsCount, mapCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts`).Scan(&ftsCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts_map`).Scan(&mapCount); err != nil {
		t.Fatal(err)
	}
	if ftsCount != 2 || mapCount != 2 {
		t.Fatalf("expected 2 rows in both tables, got fts=%d map=%d", ftsCount, mapCount)
	}

	// Verify newest m1 rowid survived.
	var content string
	if err := db.QueryRowContext(ctx, `SELECT f.content FROM messages_fts f JOIN messages_fts_map m ON f.rowid = m.fts_rowid WHERE m.message_id = 'm1'`).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if content != "new m1 text" {
		t.Fatalf("expected newest m1 row to survive, got %q", content)
	}

	// Second call is an immediate no-op.
	res2, err := EnsureMessagesFtsMap(ctx, db)
	if err != nil {
		t.Fatalf("second EnsureMessagesFtsMap: %v", err)
	}
	if res2.Mapped != 0 || res2.OrphansReaped != 0 {
		t.Fatalf("expected no-op on second call, got %+v", res2)
	}
}

func TestEnsureActivityOcrFtsAndDeferredRun(t *testing.T) {
	ctx := context.Background()
	db := openMigratedDB(t)

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	must(`INSERT INTO activity_sessions (id, started_at, created_at, updated_at) VALUES ('s1', 1, 1, 1)`)
	must(`INSERT INTO activity_snapshots (id, session_id, timestamp, file_path, created_at) VALUES ('sn1', 's1', 1, '/tmp/a.jpg', 1)`)
	must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at) VALUES ('f1', 'sn1', 's1', 'hello kubernetes cluster', 24, 3, 10)`)
	must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at) VALUES ('f2', 'sn1', 's1', '', 0, 0, 20)`)
	must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at) VALUES ('f3', 'sn1', 's1', '你好世界 trigram test', 17, 3, 30)`)

	RunDeferredFTSIndexes(ctx, db)

	var idxExists int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_activity_ocr_frames_embedded_time'`).Scan(&idxExists); err != nil || idxExists != 1 {
		t.Fatalf("expected idx_activity_ocr_frames_embedded_time to exist, err=%v", err)
	}

	var matched int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"kubernetes"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected 1 kubernetes trigram match, got %d (err=%v)", matched, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"你好世"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected 1 CJK trigram match, got %d (err=%v)", matched, err)
	}

	// Empty text frame f2 must not be indexed.
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts`).Scan(&total); err != nil || total != 2 {
		t.Fatalf("expected 2 non-empty frames indexed, got %d (err=%v)", total, err)
	}

	// Idempotent second call.
	n, err := EnsureActivityOcrFts(ctx, db)
	if err != nil || n != 0 {
		t.Fatalf("expected 0 on second call, got %d (err=%v)", n, err)
	}
}
