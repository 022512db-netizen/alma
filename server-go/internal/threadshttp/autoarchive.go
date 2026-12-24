package threadshttp

// Auto-archive inactive chats (chat.autoArchiveInactiveDays, Off by
// default): electron/thread-auto-archive.ts, which Node runs when the Go
// server is not in front (ALMA_GO_THREAD_AUTO_ARCHIVE=1 keeps it idle).
//
// A chat with no new message for N days is archived as a person archives
// one: metadata.gtdStatus "archived", archivedFrom the status it had, and
// autoArchivedAt. GTD mode shows it under Archived; Simple and Projects
// modes move it to the Archived shelf. The write is metadata only, with
// skipUpdatedAt, broadcast as thread_updated: the message array and
// activePath are never touched (CLAUDE.md, postmortem/011).
//
// Left alone: favorited and pinned chats, one generating, GTD To Do and
// In Progress, Cron / prompt-app / team-channel threads, a bot's own chat
// (bots.dm_thread_id or metadata.botDm, Alma's main one included: the
// sidebar's Bots group opens it; Discord: cheng), and one archived
// here before and brought back with nothing new since (autoArchivedAt at
// or after its last activity), so an Unarchive sticks.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AutoArchiveEnv tells Node that Go runs the sweep.
const AutoArchiveEnv = "ALMA_GO_THREAD_AUTO_ARCHIVE"

// AutoArchiveInterval is the sweep's clock.
const AutoArchiveInterval = time.Hour

// aaPollInterval is how often RunAutoArchive checks the wall clock so waking
// from laptop sleep triggers a due sweep within a minute instead of waiting
// for a 1-hour monotonic ticker (which pauses during macOS sleep).
const (
	aaPollInterval    = time.Minute
	aaRetryInterval   = 2 * time.Second
	aaMaxFastRetries  = 15
	autoArchiveMaxDays = 3650
)

// AutoArchiveDays is the setting's days from the stored settings; 0 when
// off or not a positive number (Number(v) as autoArchiveDays does).
func AutoArchiveDays(settings *jsonx.Object) float64 {
	if settings == nil {
		return 0
	}
	chat, ok := jsonx.AsObject(settings.Val("chat"))
	if !ok {
		return 0
	}
	v := chat.Val("autoArchiveInactiveDays")
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case string:
		if strings.TrimSpace(x) == "" {
			return 0
		}
		n = jsonx.ToNumber(x)
	default:
		return 0
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 {
		return 0
	}
	return math.Min(n, autoArchiveMaxDays)
}

// autoArchiveCandidatesSQL is AUTO_ARCHIVE_CANDIDATES_SQL.
const autoArchiveCandidatesSQL = `SELECT t.id, t.title, t.metadata, t.is_generating, t.is_favorited, t.is_favorite_pinned,
       t.sidebar_pin_slot, t.prompt_app_id, t.updated_at,
       (SELECT MAX(m.created_at) FROM chat_messages m WHERE m.thread_id = t.id) AS last_message_at
  FROM chat_threads t
 WHERE t.updated_at < ?`

type aaCandidate struct {
	id, title, metadata                   string
	generating, favorited, favoritePinned bool
	pinSlot, promptApp                    bool
	updatedAt, lastMessageAt              string
}

func scanCandidates(ctx context.Context, q dbtx, query string, args ...any) ([]aaCandidate, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []aaCandidate
	for rows.Next() {
		var (
			id                       string
			title, meta, app         sql.NullString
			gen, fav, favPin, slot   sql.NullInt64
			updatedAt, lastMessageAt sql.NullString
		)
		if err := rows.Scan(&id, &title, &meta, &gen, &fav, &favPin, &slot, &app, &updatedAt, &lastMessageAt); err != nil {
			return nil, err
		}
		out = append(out, aaCandidate{
			id: id, title: title.String, metadata: meta.String,
			generating: gen.Valid && gen.Int64 != 0, favorited: fav.Valid && fav.Int64 != 0, favoritePinned: favPin.Valid && favPin.Int64 != 0,
			pinSlot: slot.Valid, promptApp: app.Valid && app.String != "",
			updatedAt: updatedAt.String, lastMessageAt: lastMessageAt.String,
		})
	}
	return out, rows.Err()
}

// aaTruthy is JavaScript truthiness over encoding/json values.
func aaTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return true
}

// autoArchivePatch is autoArchivePatch: the metadata that archives c now,
// or nil when it stays.
func autoArchivePatch(c aaCandidate, cutoff, now string, busy func(string) bool) *jsonx.Object {
	meta := map[string]any{}
	if c.metadata != "" {
		var v any
		if json.Unmarshal([]byte(c.metadata), &v) != nil {
			return nil
		}
		m, ok := v.(map[string]any)
		if !ok {
			if v == nil {
				m = map[string]any{}
			} else {
				return nil // not an object: leave it to a person
			}
		}
		meta = m
	}
	status, _ := meta["gtdStatus"].(string)
	if status == "" {
		status = "inbox"
	}
	switch status {
	case "archived", "todo", "in_progress":
		return nil
	}
	if c.favorited || c.favoritePinned || c.pinSlot {
		return nil
	}
	if c.generating || (busy != nil && busy(c.id)) {
		return nil
	}
	if c.promptApp || aaTruthy(meta["isCron"]) || strings.HasPrefix(c.title, "⏰ Cron:") || aaTruthy(meta["teamChannel"]) || meta["botLane"] != nil || aaTruthy(meta["botDm"]) {
		return nil
	}
	last := c.updatedAt
	if c.lastMessageAt > last {
		last = c.lastMessageAt
	}
	if last == "" || last >= cutoff {
		return nil
	}
	if at, ok := meta["autoArchivedAt"].(string); ok && at >= last {
		return nil // archived here once and brought back with nothing new since
	}
	p := jsonx.NewObject()
	p.Set("gtdStatus", "archived")
	p.Set("archivedFrom", status)
	p.Set("autoArchivedAt", now)
	return p
}

// botDMThreads is every bot's own chat (none when there is no bots table).
func botDMThreads(ctx context.Context, db *sql.DB) map[string]bool {
	out := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT dm_thread_id FROM bots WHERE dm_thread_id IS NOT NULL AND dm_thread_id != ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func aaISO(t time.Time) string { return t.UTC().Format(isoMillis) }

// SweepInactive is one pass: it archives what has been idle days days and
// broadcasts each; the archived ids come back. Each thread is checked
// again and written in its own transaction, so a status a person set a
// moment ago is not overwritten.
func (s *Service) SweepInactive(ctx context.Context, days float64, now time.Time) ([]string, error) {
	if !(days > 0) || s.ThreadSync == nil {
		return nil, nil
	}
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	cutoff := aaISO(now.Add(-time.Duration(days * float64(24*time.Hour))))
	stamp := aaISO(now)
	cands, err := scanCandidates(ctx, db, autoArchiveCandidatesSQL, cutoff)
	if err != nil {
		return nil, err
	}
	dms := botDMThreads(ctx, db)
	busy := func(id string) bool { return dms[id] || (s.Busy != nil && s.Busy(id)) }
	var done []string
	for _, c := range cands {
		if autoArchivePatch(c, cutoff, stamp, busy) == nil {
			continue
		}
		var row *jsonx.Object
		var cascaded []*jsonx.Object
		err := writeTx(ctx, db, func(tx *sql.Tx) error {
			again, err := scanCandidates(ctx, tx, autoArchiveCandidatesSQL+` AND t.id = ?`, cutoff, c.id)
			if err != nil || len(again) == 0 {
				return err
			}
			patch := autoArchivePatch(again[0], cutoff, stamp, busy)
			if patch == nil {
				return nil
			}
			upd := jsonx.NewObject()
			upd.Set("metadata", patch)
			row, err = updateRow(tx, c.id, upd, true)
			if errors.Is(err, errDefer) {
				row, err = autoArchiveMetadataFallback(tx, c.id, patch)
			}
			if err != nil || row == nil {
				return err
			}
			cascaded, err = applyLeadStatusCascadeTx(tx, c.id, "inbox", "archived", s.LeadChildren, s.Busy, stamp)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return done, ctx.Err()
			}
			log.Printf("[AutoArchive] skip %s: %v", c.id, err)
			continue
		}
		if row == nil {
			continue
		}
		done = append(done, c.id)
		if err := s.ThreadSync(ctx, "thread_updated", row); err != nil {
			log.Printf("[AutoArchive] broadcast %s: %v", c.id, err)
		}
		for _, childRow := range cascaded {
			if err := s.ThreadSync(ctx, "thread_updated", childRow); err != nil {
				log.Printf("[AutoArchive] broadcast child %v", err)
			}
		}
	}
	return done, nil
}

// autoArchiveMetadataFallback writes the archive metadata keys directly via
// SQLite json_set when updateRow returns errDefer (for example, empty-string
// metadata, a surrogate escape in another metadata key, or malformed JSON in an
// unrelated column like tools/skill_ids). Because ALMA_GO_THREAD_AUTO_ARCHIVE=1
// keeps Node's ThreadAutoArchiver idle, skipping errDefer would leave those
// threads unarchived forever. updated_at and activePath are never touched.
func autoArchiveMetadataFallback(tx dbtx, id string, patch *jsonx.Object) (*jsonx.Object, error) {
	res, err := tx.Exec(
		`UPDATE "chat_threads" SET "metadata" = json_set(CASE WHEN "metadata" IS NULL OR "metadata" = '' OR "metadata" = 'null' THEN '{}' ELSE "metadata" END, '$.gtdStatus', ?, '$.archivedFrom', ?, '$.autoArchivedAt', ?) WHERE "id" = ?`,
		patch.Val("gtdStatus"), patch.Val("archivedFrom"), patch.Val("autoArchivedAt"), id,
	)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	row, err := threadsTable.One(tx, `WHERE "id" = ?`, id)
	if err == nil || !errors.Is(err, errDefer) {
		return row, err
	}
	return scanThreadRowLenient(tx, id)
}

// scanThreadRowLenient reads a chat_threads row into the threadsTable JSON
// shape without deferring on unrelated malformed JSON columns.
func scanThreadRowLenient(tx dbtx, id string) (*jsonx.Object, error) {
	vals := make([]any, len(threadsTable.Cols))
	ptrs := make([]any, len(threadsTable.Cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	err := tx.QueryRow(`SELECT `+threadsTable.Columns()+` FROM "chat_threads" WHERE "id" = ?`, id).Scan(ptrs...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o := jsonx.NewRecord(len(threadsTable.Cols))
	for i, col := range threadsTable.Cols {
		v := vals[i]
		if v == nil {
			o.Append(col.Key, nil)
			continue
		}
		switch col.Kind {
		case dbrow.Bool:
			switch x := v.(type) {
			case bool:
				o.Append(col.Key, x)
			case int64:
				o.Append(col.Key, x == 1)
			case float64:
				o.Append(col.Key, x == 1)
			case string:
				o.Append(col.Key, jsonx.StringToNumber(x) == 1)
			default:
				o.Append(col.Key, false)
			}
		case dbrow.JSON:
			if s, ok := v.(string); ok && s != "" {
				if p, err := jsonx.Parse([]byte(s)); err == nil {
					o.Append(col.Key, p)
					continue
				}
			}
			o.Append(col.Key, nil)
		case dbrow.Int:
			switch x := v.(type) {
			case int64:
				o.Append(col.Key, float64(x))
			case float64:
				o.Append(col.Key, x)
			default:
				o.Append(col.Key, nil)
			}
		default:
			if s, ok := v.(string); ok {
				o.Append(col.Key, s)
			} else {
				o.Append(col.Key, nil)
			}
		}
	}
	return o, nil
}

type aaClock struct {
	once          sync.Once
	kick          chan struct{}
	now           func() time.Time
	interval      time.Duration
	pollInterval  time.Duration
	retryInterval time.Duration
}

func (s *Service) aaKick() chan struct{} {
	s.aa.once.Do(func() { s.aa.kick = make(chan struct{}, 1) })
	return s.aa.kick
}

// KickAutoArchive runs a pass now (the setting changed).
func (s *Service) KickAutoArchive() {
	select {
	case s.aaKick() <- struct{}{}:
	default:
	}
}

// RunAutoArchive runs a pass once Go is ready, then whenever at least
// AutoArchiveInterval of wall-clock time has elapsed (checked every minute so
// laptop sleep does not stall sweeping across days) and on each kick, with the
// days days() reads at that moment. Transient httpx.ErrDefer at startup (for
// example, while the DB handle finishes opening) is retried instead of dropped.
func (s *Service) RunAutoArchive(ctx context.Context, ready func(context.Context) error, days func(context.Context) (float64, error)) {
	if ready != nil && ready(ctx) != nil {
		return
	}
	nowFn := s.aa.now
	if nowFn == nil {
		nowFn = time.Now
	}
	interval := s.aa.interval
	if interval <= 0 {
		interval = AutoArchiveInterval
	}
	poll := s.aa.pollInterval
	if poll <= 0 {
		poll = aaPollInterval
	}
	retry := s.aa.retryInterval
	if retry <= 0 {
		retry = aaRetryInterval
	}
	kick := s.aaKick()
	var (
		lastPass   time.Time
		needsRetry bool
		fastTries  int
	)
	pass := func() {
		now := nowFn()
		n, err := days(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
			needsRetry = true
			if !errors.Is(err, httpx.ErrDefer) {
				log.Printf("[AutoArchive] settings: %v", err)
			}
			return
		}
		if n <= 0 {
			needsRetry = false
			fastTries = 0
			lastPass = now
			return
		}
		ids, err := s.SweepInactive(ctx, n, now)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
			needsRetry = true
			if !errors.Is(err, httpx.ErrDefer) {
				log.Printf("[AutoArchive] sweep: %v", err)
			}
			return
		}
		needsRetry = false
		fastTries = 0
		lastPass = now
		if len(ids) > 0 {
			log.Printf("[AutoArchive] archived %d chat(s) idle for %g+ day(s)", len(ids), n)
		}
	}
	var (
		retryTimer *time.Timer
		retryCh    <-chan time.Time
	)
	stopRetry := func() {
		if retryTimer != nil {
			retryTimer.Stop()
			retryTimer = nil
			retryCh = nil
		}
	}
	defer stopRetry()
	armRetry := func() {
		if !needsRetry || fastTries >= aaMaxFastRetries {
			stopRetry()
			return
		}
		if retryTimer == nil {
			fastTries++
			retryTimer = time.NewTimer(retry)
			retryCh = retryTimer.C
		}
	}
	pass()
	armRetry()
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retryCh:
			retryTimer = nil
			retryCh = nil
			pass()
			armRetry()
		case <-t.C:
			now := nowFn()
			if !needsRetry && !lastPass.IsZero() {
				// Round(0) strips the monotonic clock reading so elapsed
				// measures wall-clock time across macOS/Windows sleep.
				elapsed := now.Round(0).Sub(lastPass.Round(0))
				if elapsed >= 0 && elapsed < interval {
					continue
				}
			}
			pass()
			armRetry()
		case <-kick:
			fastTries = 0
			pass()
			armRetry()
		}
	}
}
