package activity

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G24: POST /api/activity-recorder/sessions/retry-failed, which is
// ActivityAnalyzer.retryFailed() (activityAnalyzer.ts) on the analyzer
// Go runs. Every failed session goes back to pending with a fresh retry
// budget (ActivityStore.resetFailedSessions), and when there were any, a
// pass runs in the background, as in Node. While the analyzer is Node's
// (Analyzer is nil or answers nil), the route is Node's too: its runOnce
// is the one that must pick the sessions up.

// resetFailedSessions is ActivityStore.resetFailedSessions.
const resetFailedSQL = `UPDATE activity_sessions
                    SET analysis_status = 'pending', analysis_error = NULL,
                        analysis_attempts = 0, analysis_retry_at = NULL, updated_at = ?
                  WHERE analysis_status = 'failed'`

func (s *Service) retryFailed(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.Analyzer == nil {
		return errDefer
	}
	st, err := s.state(r, true) // ensureActivityServices()
	if err != nil {
		return err
	}
	if !st.Store {
		return errDefer
	}
	an := s.Analyzer()
	if an == nil {
		return errDefer
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(r.Context(), resetFailedSQL, s.now().UnixMilli())
	if err != nil {
		return errDefer // nothing written: Node runs the statement and answers its error
	}
	n, err := res.RowsAffected()
	if err != nil {
		n = 0
	}
	if n > 0 {
		an.RetryPass()
	}
	o := jsonx.NewObject()
	o.Set("queued", float64(n))
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
