package activity

// G24: ActivityAnalyzer's loop (electron/services/activityAnalyzer.ts start
// / runOnce / attempt / mergePendingAdjacent) for a recorder that runs in
// Go. Node's loop handed each session to processSession here already
// (B87b, op "process"); with the recorder Go's, the loop is too, so the
// analyzer's timer no longer needs Node. A session processSession defers
// (nothing written: a model only Node can call) is Node's attempt: it runs
// there when Node is up (NodeAttempt) and otherwise waits, pending, for a
// pass that finds Node up.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"math"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The DEFAULT_ANALYZER_CONFIG values the loop reads.
const (
	analyzerFirstPass    = 120 * time.Second
	analyzerInterval     = 10 * time.Minute
	analyzerMergeGapMs   = 5 * 60 * 1000
	analyzerMaxRetries   = 5
	analyzerRetryMaxMs   = 24 * 60 * 60 * 1000
	analyzerRetriesPass  = 3
	analyzerPendingLimit = 10
)

// RetryDelayMs is retryDelayMs(attempts).
func RetryDelayMs(attempts int64) int64 {
	n := attempts
	if n < 1 {
		n = 1
	}
	if n > 30 {
		n = 30
	}
	return int64(math.Min(analyzerRetryMaxMs, retryBaseDelayMs*math.Pow(2, float64(n-1))))
}

// AnalyzerLoop is the analyzer's timer and passes.
type AnalyzerLoop struct {
	Svc *Service
	// IsUserActive is the recorder's isUserActive (nil: never active).
	IsUserActive func() bool
	// NodeAttempt runs Node's attempt() on a session processSession
	// deferred: its outcome, or ok=false when Node is not up (the session
	// waits).
	NodeAttempt func(ctx context.Context, id string) (outcome string, ok bool)
	// Pause is the wait between sessions (3 s when zero).
	Pause time.Duration
	// FirstPass and Interval override the timers (tests).
	FirstPass, Interval time.Duration

	mu      sync.Mutex
	ticker  *time.Ticker
	stopTk  chan struct{}
	running bool
	ctx     context.Context
	cancel  context.CancelFunc
}

func (a *AnalyzerLoop) active() bool { return a.IsUserActive != nil && a.IsUserActive() }

// Start is start(): a first pass after two minutes, then one every ten.
// The first pass is never cancelled, as in Node.
func (a *AnalyzerLoop) Start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ticker != nil {
		return
	}
	if a.ctx == nil {
		a.ctx, a.cancel = context.WithCancel(context.Background())
	}
	first, every := a.FirstPass, a.Interval
	if first == 0 {
		first = analyzerFirstPass
	}
	if every == 0 {
		every = analyzerInterval
	}
	ctx := a.ctx
	time.AfterFunc(first, func() {
		if ctx.Err() != nil || a.active() {
			return
		}
		if _, err := a.RunOnce(ctx); err != nil {
			log.Printf("[ActivityAnalyzer] first pass error: %v", err)
		}
	})
	a.ticker, a.stopTk = time.NewTicker(every), make(chan struct{})
	tk, stop := a.ticker, a.stopTk
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-tk.C:
				if a.active() {
					continue
				}
				go func() {
					if _, err := a.RunOnce(ctx); err != nil {
						log.Printf("[ActivityAnalyzer] periodic error: %v", err)
					}
				}()
			}
		}
	}()
}

// Stop is stop().
func (a *AnalyzerLoop) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ticker != nil {
		a.ticker.Stop()
		close(a.stopTk)
		a.ticker, a.stopTk = nil, nil
	}
}

// Close stops the loop and any pass (server shutdown).
func (a *AnalyzerLoop) Close() {
	a.Stop()
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.mu.Unlock()
}

// RetryPass is retryFailed()'s runOnce: one pass in the background, on
// the loop's context (Close cancels it). A pass already running makes it
// a no-op, as in Node; the reset sessions wait for the next one.
func (a *AnalyzerLoop) RetryPass() {
	a.mu.Lock()
	if a.ctx == nil {
		a.ctx, a.cancel = context.WithCancel(context.Background())
	}
	ctx := a.ctx
	a.mu.Unlock()
	go func() {
		if _, err := a.RunOnce(ctx); err != nil {
			log.Printf("[ActivityAnalyzer] retry-failed pass error: %v", err)
		}
	}()
}

// PassResult is runOnce's counts.
type PassResult struct{ Processed, Skipped, Analyzed, Failed, Merged, Retried int }

// RunOnce is runOnce(): merge adjacent pending sessions, analyze the
// closed pending ones, then retry failed ones whose backoff ran out.
func (a *AnalyzerLoop) RunOnce(ctx context.Context) (PassResult, error) {
	var r PassResult
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return r, nil
	}
	a.running = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.running = false
		a.mu.Unlock()
	}()
	db, err := a.Svc.db()
	if err != nil {
		return r, errors.New("activity store unavailable")
	}
	count := func(outcome string) {
		switch outcome {
		case outcomeSkipped:
			r.Skipped++
		case outcomeAnalyzed:
			r.Analyzed++
		default:
			r.Failed++
		}
	}
	if r.Merged, err = a.mergePendingAdjacent(db); err != nil {
		return r, err
	}
	pending, err := a.listSessions(db, `WHERE analysis_status = 'pending'`, analyzerPendingLimit)
	if err != nil {
		return r, err
	}
	for _, s := range pending {
		if s.endedAt == nil || *s.endedAt == 0 {
			continue // still open
		}
		outcome, ok := a.attempt(ctx, db, s)
		if !ok {
			continue
		}
		r.Processed++
		count(outcome)
		if outcome == outcomeFailed {
			// A failure ends the pass: a model that timed out or errored on
			// one session would on the next too, and a pass that kept going
			// sent one doomed request after another in the background
			// (X: @AnderLu29 — a 499 every ~30s). The rest wait for the
			// next pass; the failed one for its backoff.
			return a.passDone(r), nil
		}
		if !a.pause(ctx) {
			return r, ctx.Err()
		}
	}
	due, err := a.retryable(db)
	if err != nil {
		return r, err
	}
	for _, s := range due {
		if a.active() {
			break
		}
		outcome, ok := a.attempt(ctx, db, s)
		if !ok {
			continue
		}
		r.Processed++
		r.Retried++
		count(outcome)
		if outcome == outcomeFailed {
			break
		}
		if !a.pause(ctx) {
			return r, ctx.Err()
		}
	}
	return a.passDone(r), nil
}

// passDone logs a pass that did anything.
func (a *AnalyzerLoop) passDone(r PassResult) PassResult {
	if r.Processed > 0 || r.Merged > 0 {
		log.Printf("[ActivityAnalyzer] processed=%d analyzed=%d skipped=%d failed=%d retried=%d merged=%d",
			r.Processed, r.Analyzed, r.Skipped, r.Failed, r.Retried, r.Merged)
	}
	return r
}

func (a *AnalyzerLoop) pause(ctx context.Context) bool {
	d := a.Pause
	if d == 0 {
		d = 3 * time.Second
	}
	if d < 0 {
		return ctx.Err() == nil
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// attempt is attempt(): processSession (Go's, or Node's for a deferred
// session) plus the retry bookkeeping. ok=false: the session waits.
func (a *AnalyzerLoop) attempt(ctx context.Context, db *sql.DB, s session) (string, bool) {
	id, _ := s.id.(string)
	outcome, err := a.Svc.processByID(ctx, id)
	if errors.Is(err, errDefer) {
		if a.NodeAttempt != nil {
			if o, ok := a.NodeAttempt(ctx, id); ok {
				return o, true // Node's attempt kept its own books
			}
		}
		return "", false
	}
	if err != nil {
		msg := "Go activity analyzer: " + err.Error()
		log.Printf("[ActivityAnalyzer] session failed: %s Error: %s", id, msg)
		var status sql.NullString
		if db.QueryRow(`SELECT analysis_status FROM activity_sessions WHERE id = ?`, s.id).Scan(&status) == nil &&
			(status.String == "pending" || status.String == "failed") {
			_ = setSessionAnalysis(db, s.id, &analysis{status: "failed", errMsg: &msg}, float64(a.Svc.now().UnixMilli()))
		}
		outcome = outcomeFailed
	}
	if outcome == outcomeFailed {
		var attempts sql.NullInt64
		if db.QueryRow(`SELECT analysis_attempts FROM activity_sessions WHERE id = ?`, s.id).Scan(&attempts) == nil {
			n := attempts.Int64 + 1
			if _, err := db.Exec(`UPDATE activity_sessions SET analysis_attempts = ?, analysis_retry_at = ? WHERE id = ?`,
				n, a.Svc.now().UnixMilli()+RetryDelayMs(n), s.id); err != nil {
				log.Printf("[ActivityAnalyzer] retry bookkeeping failed: %s %v", id, err)
			}
		}
	} else {
		clearAnalysisRetry(db, id)
	}
	return outcome, true
}

func (a *AnalyzerLoop) listSessions(db *sql.DB, where string, limit int) ([]session, error) {
	rows, err := queryRows(db, `SELECT * FROM activity_sessions `+where+` ORDER BY started_at DESC LIMIT ? OFFSET ?`, limit, 0)
	if err != nil {
		return nil, err
	}
	return toSessions(rows)
}

func toSessions(rows []row) ([]session, error) {
	out := make([]session, 0, len(rows))
	for _, rw := range rows {
		s, err := toDigestSession(rw)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// retryable is listRetryableFailedSessions(now, maxRetries, retriesPerPass).
func (a *AnalyzerLoop) retryable(db *sql.DB) ([]session, error) {
	rows, err := queryRows(db, `SELECT * FROM activity_sessions
                  WHERE analysis_status = 'failed'
                    AND analysis_attempts < ?
                    AND (analysis_retry_at IS NULL OR analysis_retry_at <= ?)
                  ORDER BY COALESCE(analysis_retry_at, 0) ASC, started_at DESC
                  LIMIT ?`, analyzerMaxRetries, a.Svc.now().UnixMilli(), analyzerRetriesPass)
	if err != nil {
		return nil, err
	}
	return toSessions(rows)
}

// mergePendingAdjacent folds a pending session into the one before it
// when it starts within the merge gap of its end and they share an app.
func (a *AnalyzerLoop) mergePendingAdjacent(db *sql.DB) (int, error) {
	all, err := a.listSessions(db, `WHERE analysis_status = 'pending'`, 200)
	if err != nil {
		return 0, err
	}
	var pending []session
	for _, s := range all {
		if s.endedAt != nil && *s.endedAt != 0 {
			pending = append(pending, s)
		}
	}
	// Array.prototype.sort is stable.
	sortStable(pending, func(x, y session) bool { return x.startedAt < y.startedAt })
	merges := 0
	for i := 0; i < len(pending)-1; i++ {
		x, y := pending[i], pending[i+1]
		end := x.startedAt
		if x.endedAt != nil {
			end = *x.endedAt
		}
		gap := y.startedAt - end
		if gap < 0 || gap > analyzerMergeGapMs {
			continue
		}
		if !shareApp(x.appNames, y.appNames) && len(x.appNames) > 0 && len(y.appNames) > 0 {
			continue
		}
		if a.mergeSessionInto(db, y.id, x.id) {
			merges++
			pending = append(pending[:i+1], pending[i+2:]...)
			i--
		}
	}
	return merges, nil
}

func shareApp(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func sortStable(s []session, less func(x, y session) bool) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && less(s[j], s[j-1]); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// mergeSessionInto is ActivityStore.mergeSessionInto in one transaction.
func (a *AnalyzerLoop) mergeSessionInto(db *sql.DB, fromID, toID any) bool {
	if sameID(fromID, toID) {
		return false
	}
	fromRows, err1 := queryRows(db, `SELECT * FROM activity_sessions WHERE id = ?`, fromID)
	toRows, err2 := queryRows(db, `SELECT * FROM activity_sessions WHERE id = ?`, toID)
	if err1 != nil || err2 != nil || len(fromRows) == 0 || len(toRows) == 0 {
		return false
	}
	from, err1 := toDigestSession(fromRows[0])
	to, err2 := toDigestSession(toRows[0])
	if err1 != nil || err2 != nil {
		return false
	}
	err := func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, t := range []string{"activity_events", "activity_snapshots", "activity_ocr_frames"} {
			if _, err := tx.Exec(`UPDATE `+t+` SET session_id = ? WHERE session_id = ?`, toID, fromID); err != nil {
				return err
			}
		}
		var ec, sc int64
		var bytes float64
		if err := tx.QueryRow(`SELECT
                        (SELECT COUNT(*) FROM activity_events WHERE session_id = ?) AS ec,
                        (SELECT COUNT(*) FROM activity_snapshots WHERE session_id = ?) AS sc,
                        (SELECT COALESCE(SUM(size_bytes),0) FROM activity_snapshots WHERE session_id = ?) AS bytes`,
			toID, toID, toID).Scan(&ec, &sc, &bytes); err != nil {
			return err
		}
		merged := mergeAppNames(from.appNames, to.appNames)
		start := math.Min(from.startedAt, to.startedAt)
		endOf := func(s session) float64 {
			if s.endedAt != nil {
				return *s.endedAt
			}
			return s.startedAt
		}
		end := math.Max(endOf(from), endOf(to))
		if _, err := tx.Exec(`UPDATE activity_sessions
                       SET event_count = ?, snapshot_count = ?, total_bytes = ?,
                           app_names = ?, started_at = ?, ended_at = ?, duration_ms = ?, updated_at = ?
                     WHERE id = ?`, ec, sc, sqlNum(bytes), jsonx.MarshalString(merged), sqlNum(start), sqlNum(end),
			sqlNum(math.Max(0, end-start)), a.Svc.now().UnixMilli(), toID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM activity_sessions WHERE id = ?`, fromID); err != nil {
			return err
		}
		return tx.Commit()
	}()
	if err != nil {
		log.Printf("[ActivityStore] mergeSessionInto failed: %v", err)
		return false
	}
	if id, ok := fromID.(string); ok {
		invalidatePerAppCache(db, id)
	}
	if id, ok := toID.(string); ok {
		invalidatePerAppCache(db, id)
	}
	return true
}

func sameID(a, b any) bool {
	x, ok1 := a.(string)
	y, ok2 := b.(string)
	return ok1 && ok2 && x == y
}

// mergeAppNames is mergeAppNameLists: a's then b's non-blank names, once.
func mergeAppNames(a, b []string) []any {
	seen := map[string]bool{}
	out := []any{}
	for _, list := range [][]string{a, b} {
		for _, x := range list {
			if jsonx.TrimJS(x) != "" && !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
	}
	return out
}
