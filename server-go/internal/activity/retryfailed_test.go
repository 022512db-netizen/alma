package activity

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G24: POST sessions/retry-failed on the analyzer Go runs
// (ActivityAnalyzer.retryFailed, ActivityStore.resetFailedSessions).
func TestRetryFailed(t *testing.T) {
	f := setupModel(t, "")
	f.exec(t, `ALTER TABLE activity_sessions ADD COLUMN analysis_attempts INTEGER NOT NULL DEFAULT 0`)
	f.exec(t, `ALTER TABLE activity_sessions ADD COLUMN analysis_retry_at INTEGER`)
	ins := func(id string, ended any, status string) {
		f.exec(t, `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, event_count, snapshot_count, analysis_status,
			analysis_error, analysis_attempts, analysis_retry_at, created_at, updated_at)
			VALUES (?, ?, ?, 1000, 1, 0, ?, 'boom', 5, 99, 1, 1)`, id, t0, ended, status)
	}
	// Hours apart: the pass merges none of them.
	ins("failed-closed", t0+1000, "failed")
	f.exec(t, `UPDATE activity_sessions SET started_at = ?, ended_at = ? WHERE id = 'failed-closed'`, t0-7_200_000, t0-7_199_000)
	ins("failed-open", nil, "failed")
	ins("analyzed", t0+1000, "analyzed")
	f.exec(t, `UPDATE activity_sessions SET started_at = ?, ended_at = ? WHERE id = 'analyzed'`, t0+7_200_000, t0+7_201_000)

	post := func() (string, error) {
		w, err := routetest.Do(t, f.reg, "POST", "/api/activity-recorder/sessions/retry-failed", "{}")
		if err != nil {
			return "", err
		}
		if w.Code != 200 {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String()), nil
	}
	failed := func() int {
		var n int
		_ = f.db.QueryRow(`SELECT COUNT(*) FROM activity_sessions WHERE analysis_status = 'failed'`).Scan(&n)
		return n
	}
	// The analyzer is Node's: Node answers, nothing reset.
	if _, err := post(); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("no Analyzer:", err)
	}
	var loop *AnalyzerLoop
	f.svc.Analyzer = func() *AnalyzerLoop { return loop }
	if _, err := post(); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("nil loop:", err)
	}
	f.st.Store = false
	loop = &AnalyzerLoop{Svc: f.svc, Pause: -1}
	if _, err := post(); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("no store:", err)
	}
	if n := failed(); n != 2 {
		t.Fatal("reset while deferring:", n)
	}
	f.st.Store = true
	ensures := *f.ensure

	b, err := post()
	if err != nil || b != `{"queued":2}` {
		t.Fatal(b, err)
	}
	if *f.ensure != ensures+1 {
		t.Fatal("ensureActivityServices() not run")
	}
	row := func(id string) string {
		var st, desc, errMsg, retry any
		var att, upd int64
		if err := f.db.QueryRow(`SELECT analysis_status, analysis_description, analysis_error, analysis_attempts, analysis_retry_at, updated_at
			FROM activity_sessions WHERE id = ?`, id).Scan(&st, &desc, &errMsg, &att, &retry, &upd); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%v|%v|%v|%d|%v|%d", st, desc, errMsg, att, retry, upd)
	}
	now := f.now.UnixMilli()
	// The background pass: the closed one is analyzed (below threshold),
	// the open one waits, pending, with a fresh budget.
	deadline := time.Now().Add(3 * time.Second)
	for row("failed-closed") != fmt.Sprintf("skipped|Below threshold — not analyzed.|<nil>|0|<nil>|%d", now) {
		if time.Now().After(deadline) {
			t.Fatal("failed-closed:", row("failed-closed"))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got, want := row("failed-open"), fmt.Sprintf("pending|<nil>|<nil>|0|<nil>|%d", now); got != want {
		t.Fatalf("failed-open: %s, want %s", got, want)
	}
	if got := row("analyzed"); got != "analyzed|<nil>|boom|5|99|1" {
		t.Fatal("analyzed:", got)
	}
	// Nothing failed: queued 0, and no pass.
	if b, err := post(); err != nil || b != `{"queued":0}` {
		t.Fatal(b, err)
	}
	if len(f.prompts()) != 0 {
		t.Fatal("a model call")
	}
	loop.Close()
}
