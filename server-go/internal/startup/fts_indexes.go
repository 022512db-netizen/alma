package startup

import (
	"context"
	"database/sql"
	"log"
	"os"
	"strings"
	"time"
)

const (
	ftsOrphanReapBatch = 500
	ftsOrphanReapYield = 5 * time.Millisecond
)

// FtsMapResult reports what EnsureMessagesFtsMap populated and reclaimed.
type FtsMapResult struct {
	Mapped        int
	OrphansReaped int
}

// RunDeferredFTSIndexes ensures post-first-paint performance indexes exist in
// pure-Go mode (G24+ where the Node child may never start):
//   - idx_activity_snapshots_tier_time (tier demotion ordering without temp B-tree)
//   - idx_activity_sessions_id_lower (case-insensitive prefix lookup B-tree seek)
//   - idx_activity_ocr_frames_embedded_time (partial index for semantic OCR)
//   - messages_fts_map + dead FTS5 orphan reaping (N10, ~3,000x-10,000x deletes)
//   - activity_ocr_fts trigram FTS5 (N12, ~260x-2,600x OCR substring search)
//
// Errors are logged and ignored so background indexing never disrupts serving;
// queries fall back cleanly until the corresponding fts_metadata flag is '1'.
// Runs outside schema.Migrate and startup.Run so schema golden snapshots and
// startup contract fixtures remain untouched.
func RunDeferredFTSIndexes(ctx context.Context, db *sql.DB) {
	if db == nil || ctx.Err() != nil {
		return
	}
	if tableExists(ctx, db, "activity_snapshots") {
		if _, err := db.ExecContext(ctx,
			`CREATE INDEX IF NOT EXISTS idx_activity_snapshots_tier_time ON activity_snapshots(storage_tier, timestamp)`,
		); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred activity_snapshots index failed: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`CREATE INDEX IF NOT EXISTS idx_activity_snapshots_session_created ON activity_snapshots(session_id, created_at)`,
		); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred activity_snapshots session_created index failed: %v", err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	if tableExists(ctx, db, "activity_sessions") {
		if _, err := db.ExecContext(ctx,
			`CREATE INDEX IF NOT EXISTS idx_activity_sessions_id_lower ON activity_sessions(LOWER(id))`,
		); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred activity_sessions id_lower index failed: %v", err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	if tableExists(ctx, db, "activity_ocr_frames") {
		if _, err := db.ExecContext(ctx,
			`CREATE INDEX IF NOT EXISTS idx_activity_ocr_frames_embedded_time ON activity_ocr_frames(created_at DESC) WHERE embedding IS NOT NULL`,
		); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred activity_ocr_frames index failed: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`CREATE INDEX IF NOT EXISTS idx_activity_ocr_frames_session_created ON activity_ocr_frames(session_id, created_at)`,
		); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred activity_ocr_frames session_created index failed: %v", err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	ensureDeferredQueryIndexes(ctx, db)
	if ctx.Err() != nil {
		return
	}
	if seeded, err := EnsureActivitySnapshotStats(ctx, db); err != nil {
		if ctx.Err() == nil {
			log.Printf("[alma-server] activity_snapshots size counter setup failed: %v", err)
		}
	} else if seeded {
		log.Printf("[alma-server] activity_snapshots_total_bytes counter & triggers ready")
	}
	if ctx.Err() != nil {
		return
	}
	if res, err := EnsureMessagesFtsMap(ctx, db); err != nil {
		if ctx.Err() == nil {
			log.Printf("[alma-server] messages_fts_map setup failed: %v", err)
		}
	} else if res.Mapped > 0 || res.OrphansReaped > 0 {
		log.Printf("[alma-server] messages_fts_map ready (%d mapped, %d dead FTS orphans reaped)", res.Mapped, res.OrphansReaped)
	}
	if ctx.Err() != nil {
		return
	}
	var reclaimed bool
	if migrated, err := EnsureMessagesFtsContentless(ctx, db); err != nil {
		if ctx.Err() == nil {
			log.Printf("[alma-server] messages_fts contentless upgrade failed: %v", err)
		}
	} else if migrated > 0 {
		log.Printf("[alma-server] messages_fts contentless ready (%d rows migrated)", migrated)
		reclaimed = true
	}
	if ctx.Err() != nil {
		return
	}
	if indexed, err := EnsureActivityOcrFts(ctx, db); err != nil {
		if ctx.Err() == nil {
			log.Printf("[alma-server] activity_ocr_fts setup failed: %v", err)
		}
	} else if indexed > 0 {
		log.Printf("[alma-server] activity_ocr_fts trigram ready (%d frames indexed)", indexed)
		reclaimed = true
	}
	if reclaimed && ctx.Err() == nil {
		reclaimIncrementalFreelist(ctx, db)
	}
	if ctx.Err() != nil {
		return
	}
	if indexed, err := EnsureChatThreadsTitleFts(ctx, db); err != nil {
		if ctx.Err() == nil {
			log.Printf("[alma-server] chat_threads_title_fts setup failed: %v", err)
		}
	} else if indexed > 0 {
		log.Printf("[alma-server] chat_threads_title_fts trigram ready (%d threads indexed)", indexed)
	}
}

// EnsureDeferredQueryIndexes creates post-first-paint B-tree indexes that
// eliminate full table scans on usage aggregations, idle TTL pruning, channel
// bridge routing (+ unindexed FK ON DELETE CASCADE), and sorted listings
// without modifying schema.golden.
func ensureDeferredQueryIndexes(ctx context.Context, db *sql.DB) {
	specs := []struct {
		table string
		name  string
		ddl   string
	}{
		{"aux_usage_records", "idx_aux_usage_records_timestamp", `CREATE INDEX IF NOT EXISTS idx_aux_usage_records_timestamp ON aux_usage_records(timestamp)`},
		{"aux_usage_records", "idx_aux_usage_records_created_at", `CREATE INDEX IF NOT EXISTS idx_aux_usage_records_created_at ON aux_usage_records(created_at)`},
		{"usage_records", "idx_usage_records_timestamp", `CREATE INDEX IF NOT EXISTS idx_usage_records_timestamp ON usage_records(timestamp)`},
		{"agent_op_trace_steps", "idx_agent_op_trace_steps_created_at", `CREATE INDEX IF NOT EXISTS idx_agent_op_trace_steps_created_at ON agent_op_trace_steps(created_at)`},
		{"model_capabilities_cache", "idx_model_capabilities_cache_updated_at", `CREATE INDEX IF NOT EXISTS idx_model_capabilities_cache_updated_at ON model_capabilities_cache(updated_at)`},
		{"channel_mappings", "idx_channel_mappings_thread_active", `CREATE INDEX IF NOT EXISTS idx_channel_mappings_thread_active ON channel_mappings(thread_id, is_active)`},
		{"channel_mappings", "idx_channel_mappings_platform_chat_user", `CREATE INDEX IF NOT EXISTS idx_channel_mappings_platform_chat_user ON channel_mappings(platform, external_chat_id, external_user_id)`},
		{"channel_mappings", "idx_channel_mappings_ext_chat_active", `CREATE INDEX IF NOT EXISTS idx_channel_mappings_ext_chat_active ON channel_mappings(external_chat_id, is_active)`},
		{"chat_threads", "idx_threads_workspace_updated", `CREATE INDEX IF NOT EXISTS idx_threads_workspace_updated ON chat_threads(workspace_id, updated_at)`},
		{"memories", "idx_memories_user_updated", `CREATE INDEX IF NOT EXISTS idx_memories_user_updated ON memories(user_id, updated_at)`},
		{"activity_events", "idx_activity_events_session_kind_ts", `CREATE INDEX IF NOT EXISTS idx_activity_events_session_kind_ts ON activity_events(session_id, kind, timestamp, app_name)`},
	}
	checked := make(map[string]bool, len(specs))
	for _, s := range specs {
		if ctx.Err() != nil {
			return
		}
		exists, seen := checked[s.table]
		if !seen {
			exists = tableExists(ctx, db, s.table)
			checked[s.table] = exists
		}
		if !exists {
			continue
		}
		if _, err := db.ExecContext(ctx, s.ddl); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred %s index failed: %v", s.name, err)
		}
	}
	// Populate sqlite_stat1 once for usage tables so SQLite picks
	// idx_*_timestamp range seeks over scanning idx_*_model_date on
	// open-ended `WHERE timestamp >= ? GROUP BY model, day` queries.
	for _, pair := range [][2]string{
		{"aux_usage_records", "idx_aux_usage_records_timestamp"},
		{"usage_records", "idx_usage_records_timestamp"},
		{"activity_events", "idx_activity_events_session_kind_ts"},
	} {
		if ctx.Err() != nil {
			return
		}
		if !checked[pair[0]] {
			continue
		}
		var one int
		if db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_stat1 WHERE idx = ? LIMIT 1`, pair[1]).Scan(&one) == nil {
			continue
		}
		if _, err := db.ExecContext(ctx, `ANALYZE `+pair[0]); err != nil && ctx.Err() == nil {
			log.Printf("[alma-server] deferred ANALYZE %s failed: %v", pair[0], err)
		}
	}
}

func tableExists(ctx context.Context, db *sql.DB, name string) bool {
	var one int
	return db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`, name).Scan(&one) == nil
}

// reclaimIncrementalFreelist returns freed pages to the OS in bounded slices
// after a one-time FTS shadow-table migration when auto_vacuum = INCREMENTAL (2).
func reclaimIncrementalFreelist(ctx context.Context, db *sql.DB) {
	var mode int
	if db.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&mode) != nil || mode != 2 {
		return
	}
	for i := 0; i < 128 && ctx.Err() == nil; i++ {
		var free int
		if db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free) != nil || free <= 0 {
			return
		}
		if _, err := db.ExecContext(ctx, `PRAGMA incremental_vacuum(1024)`); err != nil {
			return
		}
		timer := time.NewTimer(ftsOrphanReapYield)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func ftsMetaValue(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string) string {
	var v string
	if q.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = ?`, key).Scan(&v) == nil {
		return v
	}
	return ""
}

func ftsMetaReady(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string) bool {
	return ftsMetaValue(ctx, q, key) == "1"
}

type orphanFtsRow struct {
	rowid     int64
	messageID string
}

type latestFtsRow struct {
	rowid    int64
	threadID string
}

// EnsureMessagesFtsMap creates and backfills messages_fts_map (keyed by
// fts_metadata.key = 'fts_map_v1') while reaping dead orphan and duplicate
// messages_fts rows. Large orphan backlogs are deleted in bounded 500-row
// BEGIN IMMEDIATE batches (yielding briefly between slices) so active chat
// writes are never blocked for seconds.
func EnsureMessagesFtsMap(ctx context.Context, db *sql.DB) (FtsMapResult, error) {
	var out FtsMapResult
	if !tableExists(ctx, db, "messages_fts") || !tableExists(ctx, db, "chat_messages") || !tableExists(ctx, db, "fts_metadata") {
		return out, nil
	}
	if ftsMetaReady(ctx, db, "fts_map_v1") || ftsMetaReady(ctx, db, "messages_fts_contentless") {
		return out, nil
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS messages_fts_map (
			message_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			fts_rowid INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_messages_fts_map_thread ON messages_fts_map(thread_id);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_fts_map_rowid ON messages_fts_map(fts_rowid);
	`); err != nil {
		return out, err
	}

	// Phase 1: identify dead orphan rowids without holding a write lock, then
	// delete them in small guarded BEGIN IMMEDIATE batches.
	liveIDs, err := loadLiveMessageIDs(ctx, db)
	if err != nil {
		return out, err
	}
	var orphans []orphanFtsRow
	rows, err := db.QueryContext(ctx, `SELECT rowid, message_id FROM messages_fts`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var rid int64
		var mid string
		if err := rows.Scan(&rid, &mid); err != nil {
			rows.Close()
			return out, err
		}
		if _, ok := liveIDs[mid]; !ok {
			orphans = append(orphans, orphanFtsRow{rowid: rid, messageID: mid})
		}
	}
	if err := rows.Close(); err != nil {
		return out, err
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()

	for start := 0; start < len(orphans); start += ftsOrphanReapBatch {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		end := start + ftsOrphanReapBatch
		if end > len(orphans) {
			end = len(orphans)
		}
		deleted, err := reapOrphanBatch(ctx, conn, orphans[start:end])
		if err != nil {
			return out, err
		}
		out.OrphansReaped += deleted
		if end < len(orphans) && ftsOrphanReapYield > 0 {
			timer := time.NewTimer(ftsOrphanReapYield)
			select {
			case <-ctx.Done():
				timer.Stop()
				return out, ctx.Err()
			case <-timer.C:
			}
		}
	}

	// Phase 2: atomic snapshot under BEGIN IMMEDIATE to reap any remaining
	// orphans or duplicate rowids, populate messages_fts_map, and flip fts_map_v1.
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return out, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	if ftsMetaReady(ctx, conn, "fts_map_v1") {
		return out, nil
	}

	liveIDs, err = loadLiveMessageIDs(ctx, conn)
	if err != nil {
		return out, err
	}
	latest := make(map[string]latestFtsRow, len(liveIDs))
	var dead []int64

	frows, err := conn.QueryContext(ctx, `SELECT rowid, message_id, thread_id FROM messages_fts`)
	if err != nil {
		return out, err
	}
	for frows.Next() {
		var rid int64
		var mid, tid string
		if err := frows.Scan(&rid, &mid, &tid); err != nil {
			frows.Close()
			return out, err
		}
		if _, ok := liveIDs[mid]; !ok {
			dead = append(dead, rid)
			continue
		}
		if prev, exists := latest[mid]; exists {
			if rid > prev.rowid {
				dead = append(dead, prev.rowid)
				latest[mid] = latestFtsRow{rowid: rid, threadID: tid}
			} else {
				dead = append(dead, rid)
			}
		} else {
			latest[mid] = latestFtsRow{rowid: rid, threadID: tid}
		}
	}
	if err := frows.Close(); err != nil {
		return out, err
	}
	if err := frows.Err(); err != nil {
		return out, err
	}

	if len(dead) > 0 {
		delStmt, err := conn.PrepareContext(ctx, `DELETE FROM messages_fts WHERE rowid = ?`)
		if err != nil {
			return out, err
		}
		for _, rid := range dead {
			if _, err := delStmt.ExecContext(ctx, rid); err != nil {
				delStmt.Close()
				return out, err
			}
		}
		delStmt.Close()
		out.OrphansReaped += len(dead)
	}

	if _, err := conn.ExecContext(ctx, `DELETE FROM messages_fts_map`); err != nil {
		return out, err
	}
	putStmt, err := conn.PrepareContext(ctx, `INSERT OR REPLACE INTO messages_fts_map (message_id, thread_id, fts_rowid) VALUES (?, ?, ?)`)
	if err != nil {
		return out, err
	}
	for mid, v := range latest {
		if _, err := putStmt.ExecContext(ctx, mid, v.threadID, v.rowid); err != nil {
			putStmt.Close()
			return out, err
		}
	}
	putStmt.Close()

	if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('fts_map_v1', '1')`); err != nil {
		return out, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return out, err
	}
	committed = true
	out.Mapped = len(latest)
	return out, nil
}

func loadLiveMessageIDs(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (map[string]struct{}, error) {
	rows, err := q.QueryContext(ctx, `SELECT id FROM chat_messages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[string]struct{}, 1024)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = struct{}{}
	}
	return ids, rows.Err()
}

func reapOrphanBatch(ctx context.Context, conn *sql.Conn, batch []orphanFtsRow) (int, error) {
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	// Guard with message_id match and NOT EXISTS so an FTS5 rowid reused by a
	// concurrent insert between Phase 1 scan and this batch is never touched.
	stmt, err := conn.PrepareContext(ctx,
		`DELETE FROM messages_fts WHERE rowid = ? AND message_id = ? AND NOT EXISTS (SELECT 1 FROM chat_messages WHERE id = ?)`,
	)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	deleted := 0
	for _, r := range batch {
		res, err := stmt.ExecContext(ctx, r.rowid, r.messageID, r.messageID)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted += int(n)
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return 0, err
	}
	committed = true
	return deleted, nil
}

// EnsureMessagesFtsContentless upgrades messages_fts from storing a full
// duplicate tokenized copy in messages_fts_content (~53 MiB on real DBs) to
// SQLite FTS5 content='', contentless_delete=1. Every fts_rowid is preserved
// identically without re-running jieba tokenization; searches and deletes join
// against messages_fts_map via UNIQUE INDEX idx_messages_fts_map_rowid.
// Set ALMA_NO_MESSAGES_FTS_CONTENTLESS=1 to skip upgrading.
func EnsureMessagesFtsContentless(ctx context.Context, db *sql.DB) (int, error) {
	if os.Getenv("ALMA_NO_MESSAGES_FTS_CONTENTLESS") == "1" {
		return 0, nil
	}
	if !tableExists(ctx, db, "messages_fts") || !tableExists(ctx, db, "messages_fts_map") || !tableExists(ctx, db, "fts_metadata") {
		return 0, nil
	}
	if !ftsMetaReady(ctx, db, "fts_map_v1") {
		return 0, nil
	}
	if _, err := db.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_fts_map_rowid ON messages_fts_map(fts_rowid)`); err != nil {
		return 0, err
	}
	if ftsMetaReady(ctx, db, "messages_fts_contentless") {
		return 0, nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	if !ftsMetaReady(ctx, conn, "fts_map_v1") || ftsMetaReady(ctx, conn, "messages_fts_contentless") {
		return 0, nil
	}
	var createSQL string
	if err := conn.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'messages_fts'`).Scan(&createSQL); err != nil {
		return 0, err
	}
	if strings.Contains(strings.ToLower(createSQL), "content=''") {
		if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('messages_fts_contentless', '1')`); err != nil {
			return 0, err
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return 0, err
		}
		committed = true
		return 0, nil
	}
	if _, err := conn.ExecContext(ctx, `DROP TABLE IF EXISTS messages_fts_new`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `CREATE VIRTUAL TABLE messages_fts_new USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content, content='', contentless_delete=1)`); err != nil {
		return 0, err
	}
	res, err := conn.ExecContext(ctx, `
		INSERT INTO messages_fts_new(rowid, message_id, thread_id, content)
		SELECT f.rowid, m.message_id, m.thread_id, f.content
		FROM messages_fts f
		JOIN messages_fts_map m ON m.fts_rowid = f.rowid
	`)
	if err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `DROP TABLE messages_fts`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `ALTER TABLE messages_fts_new RENAME TO messages_fts`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('messages_fts_contentless', '1')`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return 0, err
	}
	committed = true
	n, _ := res.RowsAffected()
	return int(n), nil
}

// EnsureActivityOcrFts creates or upgrades the deferred trigram FTS5 index
// over activity_ocr_frames(text). By default uses external-content FTS5
// (ocr_fts_trigram = '2', content='activity_ocr_frames', content_rowid='rowid')
// maintained by SQLite triggers (including ON DELETE CASCADE), eliminating the
// duplicate activity_ocr_fts_content shadow table (~16.4 MiB on real DBs).
// Set ALMA_NO_OCR_FTS_EXT_CONTENT=1 to keep/create standalone v1 ('1').
func EnsureActivityOcrFts(ctx context.Context, db *sql.DB) (int, error) {
	if !tableExists(ctx, db, "activity_ocr_frames") || !tableExists(ctx, db, "fts_metadata") {
		return 0, nil
	}
	noExt := os.Getenv("ALMA_NO_OCR_FTS_EXT_CONTENT") == "1"
	hasV2 := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) bool {
		if ftsMetaValue(ctx, q, "ocr_fts_trigram") != "2" {
			return false
		}
		var cnt int
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('trg_activity_ocr_fts_ai','trg_activity_ocr_fts_ad','trg_activity_ocr_fts_au')`).Scan(&cnt) == nil && cnt == 3
	}
	if noExt {
		v := ftsMetaValue(ctx, db, "ocr_fts_trigram")
		if v == "1" || v == "2" {
			return 0, nil
		}
		if _, err := db.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS activity_ocr_fts USING fts5(frame_id UNINDEXED, text, tokenize='trigram')`); err != nil {
			return 0, err
		}
	} else if hasV2(db) {
		return 0, nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	if noExt {
		v := ftsMetaValue(ctx, conn, "ocr_fts_trigram")
		if v == "1" || v == "2" {
			return 0, nil
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM activity_ocr_fts`); err != nil {
			return 0, err
		}
		res, err := conn.ExecContext(ctx, `INSERT INTO activity_ocr_fts (frame_id, text) SELECT id, text FROM activity_ocr_frames WHERE text != ''`)
		if err != nil {
			return 0, err
		}
		if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('ocr_fts_trigram', '1')`); err != nil {
			return 0, err
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return 0, err
		}
		committed = true
		n, _ := res.RowsAffected()
		return int(n), nil
	}

	if hasV2(conn) {
		return 0, nil
	}
	ddl := []string{
		`DROP TRIGGER IF EXISTS trg_activity_ocr_fts_ai`,
		`DROP TRIGGER IF EXISTS trg_activity_ocr_fts_ad`,
		`DROP TRIGGER IF EXISTS trg_activity_ocr_fts_au`,
		`DROP TABLE IF EXISTS activity_ocr_fts`,
		`CREATE VIRTUAL TABLE activity_ocr_fts USING fts5(text, content='activity_ocr_frames', content_rowid='rowid', tokenize='trigram')`,
		`CREATE TRIGGER trg_activity_ocr_fts_ai
		 AFTER INSERT ON activity_ocr_frames
		 WHEN COALESCE(NEW.text, '') != ''
		 BEGIN
		   INSERT INTO activity_ocr_fts(rowid, text) VALUES (NEW.rowid, NEW.text);
		 END`,
		`CREATE TRIGGER trg_activity_ocr_fts_ad
		 AFTER DELETE ON activity_ocr_frames
		 WHEN COALESCE(OLD.text, '') != ''
		 BEGIN
		   INSERT INTO activity_ocr_fts(activity_ocr_fts, rowid, text) VALUES ('delete', OLD.rowid, OLD.text);
		 END`,
		`CREATE TRIGGER trg_activity_ocr_fts_au
		 AFTER UPDATE OF text ON activity_ocr_frames
		 WHEN COALESCE(OLD.text, '') != COALESCE(NEW.text, '')
		 BEGIN
		   INSERT INTO activity_ocr_fts(activity_ocr_fts, rowid, text)
		   SELECT 'delete', OLD.rowid, OLD.text WHERE COALESCE(OLD.text, '') != '';
		   INSERT INTO activity_ocr_fts(rowid, text)
		   SELECT NEW.rowid, NEW.text WHERE COALESCE(NEW.text, '') != '';
		 END`,
	}
	for _, s := range ddl {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return 0, err
		}
	}
	res, err := conn.ExecContext(ctx, `INSERT INTO activity_ocr_fts(rowid, text) SELECT rowid, text FROM activity_ocr_frames WHERE COALESCE(text, '') != ''`)
	if err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('ocr_fts_trigram', '2')`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return 0, err
	}
	committed = true
	n, _ := res.RowsAffected()
	return int(n), nil
}

// EnsureActivitySnapshotStats installs deferred triggers and seeds
// fts_metadata['activity_snapshots_total_bytes'] so total snapshot size reads
// are O(1) instead of scanning every activity_snapshots row.
// SQLite fires AFTER DELETE triggers on foreign-key ON DELETE CASCADE too.
func EnsureActivitySnapshotStats(ctx context.Context, db *sql.DB) (bool, error) {
	if !tableExists(ctx, db, "activity_snapshots") || !tableExists(ctx, db, "fts_metadata") {
		return false, nil
	}
	hasAll := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) bool {
		var v string
		if q.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'activity_snapshots_total_bytes'`).Scan(&v) != nil {
			return false
		}
		var cnt int
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('trg_activity_snapshots_bytes_ai','trg_activity_snapshots_bytes_ad','trg_activity_snapshots_bytes_au')`).Scan(&cnt) == nil && cnt == 3
	}
	if hasAll(db) {
		return false, nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	if hasAll(conn) {
		return false, nil
	}
	stmts := []string{
		`CREATE TRIGGER IF NOT EXISTS trg_activity_snapshots_bytes_ai
		 AFTER INSERT ON activity_snapshots
		 BEGIN
		   UPDATE fts_metadata
		      SET value = CAST(CAST(value AS INTEGER) + COALESCE(NEW.size_bytes, 0) AS TEXT)
		    WHERE key = 'activity_snapshots_total_bytes';
		 END`,
		`CREATE TRIGGER IF NOT EXISTS trg_activity_snapshots_bytes_ad
		 AFTER DELETE ON activity_snapshots
		 BEGIN
		   UPDATE fts_metadata
		      SET value = CAST(MAX(0, CAST(value AS INTEGER) - COALESCE(OLD.size_bytes, 0)) AS TEXT)
		    WHERE key = 'activity_snapshots_total_bytes';
		 END`,
		`CREATE TRIGGER IF NOT EXISTS trg_activity_snapshots_bytes_au
		 AFTER UPDATE OF size_bytes ON activity_snapshots
		 WHEN COALESCE(OLD.size_bytes, 0) != COALESCE(NEW.size_bytes, 0)
		 BEGIN
		   UPDATE fts_metadata
		      SET value = CAST(MAX(0, CAST(value AS INTEGER) - COALESCE(OLD.size_bytes, 0) + COALESCE(NEW.size_bytes, 0)) AS TEXT)
		    WHERE key = 'activity_snapshots_total_bytes';
		 END`,
		`INSERT OR REPLACE INTO fts_metadata (key, value)
		 VALUES ('activity_snapshots_total_bytes', CAST((SELECT COALESCE(SUM(size_bytes), 0) FROM activity_snapshots) AS TEXT))`,
	}
	for _, s := range stmts {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return false, err
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return false, err
	}
	committed = true
	return true, nil
}

// EnsureChatThreadsTitleFts creates, populates, and trigger-syncs the deferred
// trigram FTS5 index over chat_threads(title) when
// fts_metadata['threads_title_fts_trigram'] != '1'.
func EnsureChatThreadsTitleFts(ctx context.Context, db *sql.DB) (int, error) {
	if !tableExists(ctx, db, "chat_threads") || !tableExists(ctx, db, "fts_metadata") {
		return 0, nil
	}
	if ftsMetaReady(ctx, db, "threads_title_fts_trigram") {
		return 0, nil
	}
	if _, err := db.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS chat_threads_title_fts USING fts5(thread_id UNINDEXED, title, tokenize='trigram')`); err != nil {
		return 0, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	if ftsMetaReady(ctx, conn, "threads_title_fts_trigram") {
		return 0, nil
	}
	triggers := []string{
		`CREATE TRIGGER IF NOT EXISTS trg_chat_threads_title_fts_ai
		 AFTER INSERT ON chat_threads
		 WHEN NEW.title IS NOT NULL AND NEW.title != ''
		 BEGIN
		   INSERT OR REPLACE INTO chat_threads_title_fts (rowid, thread_id, title) VALUES (NEW.rowid, NEW.id, NEW.title);
		 END`,
		`CREATE TRIGGER IF NOT EXISTS trg_chat_threads_title_fts_ad
		 AFTER DELETE ON chat_threads
		 BEGIN
		   DELETE FROM chat_threads_title_fts WHERE rowid = OLD.rowid;
		 END`,
		`CREATE TRIGGER IF NOT EXISTS trg_chat_threads_title_fts_au
		 AFTER UPDATE OF title ON chat_threads
		 WHEN COALESCE(OLD.title, '') != COALESCE(NEW.title, '')
		 BEGIN
		   DELETE FROM chat_threads_title_fts WHERE rowid = OLD.rowid;
		   INSERT OR REPLACE INTO chat_threads_title_fts (rowid, thread_id, title)
		   SELECT NEW.rowid, NEW.id, NEW.title WHERE NEW.title IS NOT NULL AND NEW.title != '';
		 END`,
	}
	for _, s := range triggers {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return 0, err
		}
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM chat_threads_title_fts`); err != nil {
		return 0, err
	}
	res, err := conn.ExecContext(ctx, `INSERT INTO chat_threads_title_fts (rowid, thread_id, title) SELECT rowid, id, title FROM chat_threads WHERE title IS NOT NULL AND title != ''`)
	if err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO fts_metadata (key, value) VALUES ('threads_title_fts_trigram', '1')`); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return 0, err
	}
	committed = true
	n, _ := res.RowsAffected()
	return int(n), nil
}
