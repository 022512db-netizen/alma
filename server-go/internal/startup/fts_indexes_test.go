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
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_activity_events_session_kind_ts'`).Scan(&idxExists); err != nil || idxExists != 1 {
		t.Fatalf("expected idx_activity_events_session_kind_ts to exist, err=%v", err)
	}
	// Deferred ANALYZE populates sqlite_stat1 for activity_events once events exist.
	must(`INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, created_at) VALUES ('ev1', 's1', 100, 'app_focus', 'Code', 100)`)
	ensureDeferredQueryIndexes(ctx, db)
	var statExists int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_stat1 WHERE idx = 'idx_activity_events_session_kind_ts' LIMIT 1`).Scan(&statExists); err != nil || statExists != 1 {
		t.Fatalf("expected sqlite_stat1 entry for idx_activity_events_session_kind_ts, err=%v", err)
	}

	var matched int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"kubernetes"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected 1 kubernetes trigram match, got %d (err=%v)", matched, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"你好世"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected 1 CJK trigram match, got %d (err=%v)", matched, err)
	}

	// External-content v2 must not create activity_ocr_fts_content shadow table.
	var contentTbl int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'activity_ocr_fts_content'`).Scan(&contentTbl); err != nil || contentTbl != 0 {
		t.Fatalf("expected no activity_ocr_fts_content shadow table in v2, got %d (err=%v)", contentTbl, err)
	}
	var ver string
	if err := db.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'ocr_fts_trigram'`).Scan(&ver); err != nil || ver != "2" {
		t.Fatalf("expected ocr_fts_trigram='2', got %q (err=%v)", ver, err)
	}

	// Empty text frame f2 must not be indexed in docsize.
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts_docsize`).Scan(&total); err != nil || total != 2 {
		t.Fatalf("expected 2 non-empty frames indexed in docsize, got %d (err=%v)", total, err)
	}

	// Trigger sync: INSERT, UPDATE, and ON DELETE CASCADE from activity_sessions.
	must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at) VALUES ('f4', 'sn1', 's1', 'prometheus alertmanager', 23, 2, 40)`)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"prometheus"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected INSERT trigger to index f4, got %d (err=%v)", matched, err)
	}
	must(`UPDATE activity_ocr_frames SET text = 'grafana dashboard' WHERE id = 'f4'`)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"prometheus"'`).Scan(&matched); err != nil || matched != 0 {
		t.Fatalf("expected UPDATE trigger to remove old text, got %d (err=%v)", matched, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts WHERE activity_ocr_fts MATCH '"grafana"'`).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected UPDATE trigger to index new text, got %d (err=%v)", matched, err)
	}
	must(`DELETE FROM activity_sessions WHERE id = 's1'`)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_fts_docsize`).Scan(&total); err != nil || total != 0 {
		t.Fatalf("expected ON DELETE CASCADE trigger to remove all OCR FTS rows, got %d (err=%v)", total, err)
	}

	// Idempotent second call.
	n, err := EnsureActivityOcrFts(ctx, db)
	if err != nil || n != 0 {
		t.Fatalf("expected 0 on second call, got %d (err=%v)", n, err)
	}
}

func TestEnsureActivityOcrFtsRollbackV1AndUpgradeToV2(t *testing.T) {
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
	must(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at) VALUES ('f1', 'sn1', 's1', 'wayland screencopy', 18, 2, 10)`)

	t.Setenv("ALMA_NO_OCR_FTS_EXT_CONTENT", "1")
	n, err := EnsureActivityOcrFts(ctx, db)
	if err != nil || n != 1 {
		t.Fatalf("v1 build: n=%d err=%v", n, err)
	}
	var ver string
	if err := db.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'ocr_fts_trigram'`).Scan(&ver); err != nil || ver != "1" {
		t.Fatalf("expected v1 under kill switch, got %q", ver)
	}

	// Unset kill switch -> seamlessly upgrades v1 -> v2.
	t.Setenv("ALMA_NO_OCR_FTS_EXT_CONTENT", "")
	n, err = EnsureActivityOcrFts(ctx, db)
	if err != nil || n != 1 {
		t.Fatalf("v1->v2 upgrade: n=%d err=%v", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'ocr_fts_trigram'`).Scan(&ver); err != nil || ver != "2" {
		t.Fatalf("expected v2 after upgrade, got %q", ver)
	}
	var gotID string
	if err := db.QueryRowContext(ctx, `SELECT f.id FROM activity_ocr_fts idx JOIN activity_ocr_frames f ON f.rowid = idx.rowid WHERE activity_ocr_fts MATCH '"screencopy"'`).Scan(&gotID); err != nil || gotID != "f1" {
		t.Fatalf("expected f1 match after v2 upgrade, got %q (err=%v)", gotID, err)
	}
}

func TestEnsureMessagesFtsContentless(t *testing.T) {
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
	must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m1', 't1', 'alpha beta gamma')`)
	must(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m2', 't1', 'delta epsilon')`)

	if _, err := EnsureMessagesFtsMap(ctx, db); err != nil {
		t.Fatal(err)
	}
	var m1RowidBefore int64
	if err := db.QueryRowContext(ctx, `SELECT fts_rowid FROM messages_fts_map WHERE message_id = 'm1'`).Scan(&m1RowidBefore); err != nil {
		t.Fatal(err)
	}

	// Kill switch skips upgrade.
	t.Setenv("ALMA_NO_MESSAGES_FTS_CONTENTLESS", "1")
	n, err := EnsureMessagesFtsContentless(ctx, db)
	if err != nil || n != 0 {
		t.Fatalf("expected kill switch to skip, got n=%d err=%v", n, err)
	}
	t.Setenv("ALMA_NO_MESSAGES_FTS_CONTENTLESS", "")

	n, err = EnsureMessagesFtsContentless(ctx, db)
	if err != nil || n != 2 {
		t.Fatalf("expected 2 migrated rows, got n=%d err=%v", n, err)
	}

	// messages_fts_content shadow table must be gone.
	var contentTbl int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'messages_fts_content'`).Scan(&contentTbl); err != nil || contentTbl != 0 {
		t.Fatalf("expected no messages_fts_content shadow table, got %d (err=%v)", contentTbl, err)
	}
	var idxExists int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_messages_fts_map_rowid'`).Scan(&idxExists); err != nil || idxExists != 1 {
		t.Fatalf("expected idx_messages_fts_map_rowid, got %d (err=%v)", idxExists, err)
	}

	// Rowid preserved, MATCH joined through messages_fts_map finds m1.
	var gotMid string
	var gotRowid int64
	if err := db.QueryRowContext(ctx, `SELECT m.message_id, messages_fts.rowid FROM messages_fts JOIN messages_fts_map m ON m.fts_rowid = messages_fts.rowid WHERE messages_fts MATCH '"beta"'`).Scan(&gotMid, &gotRowid); err != nil {
		t.Fatal(err)
	}
	if gotMid != "m1" || gotRowid != m1RowidBefore {
		t.Fatalf("expected m1 at rowid %d, got %q at %d", m1RowidBefore, gotMid, gotRowid)
	}

	// Contentless DELETE by rowid works cleanly.
	must(`DELETE FROM messages_fts WHERE rowid = ?`, m1RowidBefore)
	must(`DELETE FROM messages_fts_map WHERE message_id = 'm1'`)
	var remain int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts WHERE messages_fts MATCH '"beta"'`).Scan(&remain); err != nil || remain != 0 {
		t.Fatalf("expected 0 beta hits after delete, got %d (err=%v)", remain, err)
	}

	// Second calls are no-ops.
	if n2, err := EnsureMessagesFtsContentless(ctx, db); err != nil || n2 != 0 {
		t.Fatalf("expected idempotent 0, got %d err=%v", n2, err)
	}
	if r2, err := EnsureMessagesFtsMap(ctx, db); err != nil || r2.Mapped != 0 || r2.OrphansReaped != 0 {
		t.Fatalf("expected EnsureMessagesFtsMap no-op on contentless, got %+v err=%v", r2, err)
	}
}
