package recorder

// The ActivityStore statements the recorder and its rotator run
// (activityStore.ts), with the same SQL and the same values.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// randomUUID is crypto.randomUUID().
func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// store runs the statements on the database db returns (nil: not open).
type store struct {
	db  func() *sql.DB
	now func() time.Time
}

var errNoDB = errors.New("activity store: database not open")

func (s *store) handle() (*sql.DB, error) {
	if s.db == nil {
		return nil, errNoDB
	}
	db := s.db()
	if db == nil {
		return nil, errNoDB
	}
	return db, nil
}

func (s *store) ms() int64 { return s.now().UnixMilli() }

// session is the part of an ActivitySessionRow the recorder reads.
type session struct {
	id            string
	startedAt     int64
	durationMs    any
	eventCount    int64
	snapshotCount int64
	appNames      []any
}

func (s *store) createSession(trigger string) (*session, error) {
	db, err := s.handle()
	if err != nil {
		return nil, err
	}
	id := "sess_" + randomUUID()
	t := s.ms()
	if _, err := db.Exec(`INSERT INTO activity_sessions (
                    id, started_at, ended_at, duration_ms, trigger_kind, app_names,
                    event_count, snapshot_count, total_bytes, analysis_status,
                    worth_memory, worth_knowledge, is_meeting, storage_tier,
                    created_at, updated_at
                ) VALUES (?, ?, NULL, NULL, ?, '[]', 0, 0, 0, 'pending', 0, 0, 0, 'hot', ?, ?)`, id, t, trigger, t, t); err != nil {
		return nil, err
	}
	return s.getSession(id)
}

// getSession is getSession(id) for an exact id (the recorder's ids).
func (s *store) getSession(id string) (*session, error) {
	db, err := s.handle()
	if err != nil {
		return nil, err
	}
	var started sql.NullInt64
	var dur sql.NullFloat64
	var events, snaps sql.NullInt64
	var apps sql.NullString
	err = db.QueryRow(`SELECT started_at, duration_ms, event_count, snapshot_count, app_names FROM activity_sessions WHERE id = ?`, id).
		Scan(&started, &dur, &events, &snaps, &apps)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &session{id: id, startedAt: started.Int64, eventCount: events.Int64, snapshotCount: snaps.Int64}
	if dur.Valid {
		out.durationMs = dur.Float64
	}
	// safeJsonParse(row.app_names, [])
	if apps.Valid && apps.String != "" {
		if v, err := jsonx.Parse([]byte(apps.String)); err == nil {
			if a, ok := v.([]any); ok {
				out.appNames = a
			}
		}
	}
	return out, nil
}

func (s *store) listOpenSessions() ([]string, error) {
	db, err := s.handle()
	if err != nil {
		return nil, err
	}
	rs, err := db.Query(`SELECT id FROM activity_sessions WHERE ended_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var ids []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rs.Err()
}

// closeSession is closeSession(id, endedAt); endedAt 0 is now().
func (s *store) closeSession(id string, endedAt int64) error {
	t := endedAt
	if t == 0 {
		t = s.ms()
	}
	sess, err := s.getSession(id)
	if err != nil || sess == nil {
		return err
	}
	db, err := s.handle()
	if err != nil {
		return err
	}
	d := t - sess.startedAt
	if d < 0 {
		d = 0
	}
	_, err = db.Exec(`UPDATE activity_sessions SET ended_at = ?, duration_ms = ?, updated_at = ? WHERE id = ?`, t, d, s.ms(), id)
	return err
}

// bindable is how better-sqlite3 binds a JS value: null, a string or a
// number; anything else throws before the statement runs.
func bindable(v any) (any, error) {
	switch v.(type) {
	case nil, string, float64:
		return v, nil
	}
	return nil, errors.New("SQLite3 can only bind numbers, strings, bigints, buffers, and null")
}

type sqlQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func getSessionOn(q sqlQuerier, id string) (*session, error) {
	var started sql.NullInt64
	var dur sql.NullFloat64
	var events, snaps sql.NullInt64
	var apps sql.NullString
	err := q.QueryRow(`SELECT started_at, duration_ms, event_count, snapshot_count, app_names FROM activity_sessions WHERE id = ?`, id).
		Scan(&started, &dur, &events, &snaps, &apps)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &session{id: id, startedAt: started.Int64, eventCount: events.Int64, snapshotCount: snaps.Int64}
	if dur.Valid {
		out.durationMs = dur.Float64
	}
	if apps.Valid && apps.String != "" {
		if v, err := jsonx.Parse([]byte(apps.String)); err == nil {
			if a, ok := v.([]any); ok {
				out.appNames = a
			}
		}
	}
	return out, nil
}

// incrementSessionCountersOn updates session counters on an existing tx or db
// so event/snapshot inserts and counter updates share a single WAL commit.
func (s *store) incrementSessionCountersOn(q sqlQuerier, id string, events, snaps, bytes int64, appName any) error {
	sess, err := getSessionOn(q, id)
	if err != nil || sess == nil {
		return err
	}
	apps := []any{}
	seen := func(v any) bool {
		for _, x := range apps {
			if sameValue(x, v) {
				return true
			}
		}
		return false
	}
	for _, a := range sess.appNames {
		switch a.(type) {
		case []any, *jsonx.Object:
			apps = append(apps, a) // objects are never equal in a Set
		default:
			if !seen(a) {
				apps = append(apps, a)
			}
		}
	}
	if jsonx.Truthy(appName) {
		name, ok := appName.(string)
		if !ok {
			return errors.New("deltas.appName.trim is not a function")
		}
		if n := jsonx.TrimJS(name); n != "" && !seen(n) {
			apps = append(apps, n)
		}
	}
	_, err = q.Exec(`UPDATE activity_sessions
                   SET event_count = event_count + ?,
                       snapshot_count = snapshot_count + ?,
                       total_bytes = total_bytes + ?,
                       app_names = ?,
                       updated_at = ?
                 WHERE id = ?`, events, snaps, bytes, string(jsonx.Marshal(apps)), s.ms(), id)
	return err
}

// sameValue is a Set's SameValueZero for the primitives JSON holds.
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && (x == y || (x != x && y != y))
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// insertEvent is insertEvent(sessionId, {timestamp, kind, appName, data}).
func (s *store) insertEvent(sessionID string, ts float64, kind string, appName any, data *jsonx.Object) error {
	db, err := s.handle()
	if err != nil {
		return err
	}
	if data == nil {
		data = jsonx.NewObject()
	}
	app, err := bindable(appName)
	if err != nil {
		return err
	}
	id := "ev_" + randomUUID()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?)`, id, sessionID, ts, kind, app, string(jsonx.Marshal(data)), s.ms()); err != nil {
		return err
	}
	if err := s.incrementSessionCountersOn(tx, sessionID, 1, 0, 0, appName); err != nil {
		return err
	}
	return tx.Commit()
}

// snapshotRow is insertSnapshot's params.
type snapshotRow struct {
	sessionID   string
	timestamp   float64
	filePath    string
	width       int
	height      int
	sizeBytes   int64
	trigger     string
	appName     any
	windowTitle *string
	hashHex     string
	histogram   []float64
	diffPct     *float64
}

func (s *store) insertSnapshot(p snapshotRow) (string, error) {
	db, err := s.handle()
	if err != nil {
		return "", err
	}
	id := "snap_" + randomUUID()
	var title, hash, hist, diff any
	app, err := bindable(p.appName)
	if err != nil {
		return "", err
	}
	if p.windowTitle != nil {
		title = *p.windowTitle
	}
	if p.hashHex != "" {
		hash = p.hashHex
	}
	if p.histogram != nil {
		a := make([]any, len(p.histogram))
		for i, v := range p.histogram {
			a[i] = v
		}
		hist = string(jsonx.Marshal(a))
	}
	if p.diffPct != nil {
		diff = *p.diffPct
	}
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO activity_snapshots (
                    id, session_id, timestamp, file_path, width, height, size_bytes,
                    trigger, app_name, window_title, hash_hex, histogram, diff_pct,
                    storage_tier, created_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'hot', ?)`,
		id, p.sessionID, p.timestamp, p.filePath, p.width, p.height, p.sizeBytes, p.trigger, app, title, hash, hist, diff, s.ms()); err != nil {
		return "", err
	}
	if err := s.incrementSessionCountersOn(tx, p.sessionID, 0, 1, p.sizeBytes, p.appName); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// insertOcrFrame is insertOcrFrame: char_count is the UTF-16 length.
func (s *store) insertOcrFrame(snapshotID, sessionID, text string) error {
	db, err := s.handle()
	if err != nil {
		return err
	}
	n := utf16Len(text)
	tokens := int64(0)
	if text != "" {
		tokens = int64(math.Ceil(float64(n) / 4))
	}
	id := "ocr_" + randomUUID()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, char_count, token_count, created_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?)`, id, snapshotID, sessionID, text, n, tokens, s.ms()); err != nil {
		return err
	}
	if text != "" {
		var ready string
		if tx.QueryRow(`SELECT value FROM fts_metadata WHERE key = 'ocr_fts_trigram'`).Scan(&ready) == nil && ready == "1" {
			_, _ = tx.Exec(`INSERT INTO activity_ocr_fts (frame_id, text) VALUES (?, ?)`, id, text)
		}
	}
	return tx.Commit()
}

func utf16Len(s string) int64 {
	n := int64(0)
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// dailySummaryDone: a non-partial daily summary with a summary exists
// for key (the recorder's skip).
func (s *store) dailySummaryDone(key string) (bool, error) {
	db, err := s.handle()
	if err != nil {
		return false, err
	}
	var summary sql.NullString
	var partial sql.NullFloat64
	err = db.QueryRow(`SELECT summary, is_partial FROM activity_summaries WHERE kind = ? AND date_key = ?`, "daily", key).Scan(&summary, &partial)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !(partial.Valid && partial.Float64 != 0) && summary.Valid && summary.String != "", nil
}

// pendingEmbedding counts OCR frames waiting for an embedding.
func (s *store) pendingEmbedding(ctx context.Context) (int, error) {
	db, err := s.handle()
	if err != nil {
		return 0, err
	}
	var n int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_ocr_frames WHERE embedding IS NULL`).Scan(&n)
	return n, err
}
