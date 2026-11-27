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
// In Progress, Cron / prompt-app / team-channel threads, and one archived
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

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AutoArchiveEnv tells Node that Go runs the sweep.
const AutoArchiveEnv = "ALMA_GO_THREAD_AUTO_ARCHIVE"

// AutoArchiveInterval is the sweep's clock.
const AutoArchiveInterval = time.Hour

const autoArchiveMaxDays = 3650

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
			pinSlot: slot.Valid, promptApp: app.Valid,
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
	if c.promptApp || aaTruthy(meta["isCron"]) || strings.HasPrefix(c.title, "⏰ Cron:") || aaTruthy(meta["teamChannel"]) {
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
	var done []string
	for _, c := range cands {
		if autoArchivePatch(c, cutoff, stamp, s.Busy) == nil {
			continue
		}
		var row *jsonx.Object
		err := writeTx(ctx, db, func(tx *sql.Tx) error {
			again, err := scanCandidates(ctx, tx, autoArchiveCandidatesSQL+` AND t.id = ?`, cutoff, c.id)
			if err != nil || len(again) == 0 {
				return err
			}
			patch := autoArchivePatch(again[0], cutoff, stamp, s.Busy)
			if patch == nil {
				return nil
			}
			upd := jsonx.NewObject()
			upd.Set("metadata", patch)
			row, err = updateRow(tx, c.id, upd, true)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return done, ctx.Err()
			}
			continue // left as it was (a metadata Node alone writes)
		}
		if row == nil {
			continue
		}
		done = append(done, c.id)
		if err := s.ThreadSync(ctx, "thread_updated", row); err != nil {
			log.Printf("[AutoArchive] broadcast %s: %v", c.id, err)
		}
	}
	return done, nil
}

type aaClock struct {
	once sync.Once
	kick chan struct{}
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

// RunAutoArchive runs a pass once Go is ready, then hourly and on each
// kick, with the days days() reads at that moment.
func (s *Service) RunAutoArchive(ctx context.Context, ready func(context.Context) error, days func(context.Context) (float64, error)) {
	if ready != nil && ready(ctx) != nil {
		return
	}
	kick := s.aaKick()
	pass := func() {
		n, err := days(ctx)
		if err != nil || n <= 0 {
			return
		}
		ids, err := s.SweepInactive(ctx, n, time.Now())
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[AutoArchive] sweep: %v", err)
		}
		if len(ids) > 0 {
			log.Printf("[AutoArchive] archived %d chat(s) idle for %g+ day(s)", len(ids), n)
		}
	}
	pass()
	t := time.NewTicker(AutoArchiveInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pass()
		case <-kick:
			pass()
		}
	}
}
