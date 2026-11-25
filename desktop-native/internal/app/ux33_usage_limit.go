package app

// T3Code turns a provider's usage limit into its own banner: "Usage limit
// reached · Resets at 3:40 PM", with a switch to resume the run when it
// lifts (UsageLimitRecoveryBanner). Alma showed the same 429 as any
// failure, "Generation error" over the raw body, and left the user to
// come back and press Retry at the right minute. Now:
//
//   - a 429, or an error coded as a rate/usage limit or exhausted quota,
//     reads "Usage limit reached", with when it resets when the provider
//     said so (the server's details.resetAt, from Retry-After and the
//     ratelimit headers);
//   - "Resume at 3:40 PM" arms a retry of the failed turn at that minute;
//     armed, the line reads "Resumes at 3:40 PM" and the button cancels
//     it. Anything that clears the error (a new message, Retry, close)
//     disarms it.

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux33Limit is a thread's usage-limit state, beside its lastError.
type ux33Limit struct {
	err     string    // the lastError it belongs to
	resetAt time.Time // zero when the provider did not say
	armed   bool
}

var ux33Now = time.Now

// ux33Parse reads a generation_error: whether it is a usage limit, and
// when that lifts.
func ux33Parse(data []byte) (bool, time.Time) {
	type det struct {
		StatusCode *int   `json:"statusCode"`
		Type       string `json:"type"`
		Code       any    `json:"code"`
		ResetAt    string `json:"resetAt"`
		Message    string `json:"message"`
	}
	var d struct {
		det
		Error   any  `json:"error"`
		Details *det `json:"details"`
	}
	if json.Unmarshal(data, &d) != nil {
		return false, time.Time{}
	}
	x := &d.det
	if d.Details != nil {
		x = d.Details
	}
	code := ""
	switch v := x.Code.(type) {
	case string:
		code = v
	case float64:
		if v == 429 {
			code = "429"
		}
	}
	k := strings.ToLower(code + " " + x.Type)
	limit := x.StatusCode != nil && *x.StatusCode == 429 || code == "429"
	for _, s := range []string{"rate_limit", "ratelimit", "usage_limit", "insufficient_quota", "quota_exceeded", "resource_exhausted", "too_many_requests"} {
		limit = limit || strings.Contains(k, s)
	}
	if !limit {
		return false, time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, x.ResetAt)
	return true, t
}

// ux33OnError records the limit of an error just shown on ts.
func (a *App) ux33OnError(ts *threadState, data []byte) {
	if a.ux33 == nil {
		a.ux33 = map[string]*ux33Limit{}
	}
	delete(a.ux33, ts.id)
	if ok, at := ux33Parse(data); ok {
		a.ux33[ts.id] = &ux33Limit{err: ts.lastError, resetAt: at}
	}
}

// ux33Of is ts's limit while its error is still the one shown.
func (a *App) ux33Of(ts *threadState) *ux33Limit {
	l := a.ux33[ts.id]
	if l == nil || ts.lastError == "" || ts.lastError != l.err {
		return nil
	}
	return l
}

// ux33Title is the error card's title.
func (a *App) ux33Title(ts *threadState) string {
	if a.ux33Of(ts) != nil {
		return i18n.T("chat.usageLimit", "Usage limit reached")
	}
	return i18n.T("errors.generationError", "Generation error")
}

// ux33Resume draws the reset line's action and runs the armed retry when
// the limit lifts. It reports whether it drew anything.
func (a *App) ux33Resume(c *ui.Context, p *theme.Palette, ts *threadState) bool {
	l := a.ux33Of(ts)
	if l == nil || l.resetAt.IsZero() {
		return false
	}
	now := ux33Now()
	if !l.resetAt.After(now) {
		return false
	}
	when := fxSysTime(l.resetAt.Local())
	if l.armed {
		if a.a1ErrAction(c, p, "resume", i18n.T("chat.cancelResume", "Don’t resume")) {
			l.armed = false
		}
		return true
	}
	if a.a1ErrAction(c, p, "resume", i18n.T("chat.resumeAt", "Resume at {{time}}", "time", when)) {
		a.ux33Arm(ts.id, l, l.resetAt.Sub(now))
	}
	return true
}

// ux33Arm retries the thread's failed turn after d, wherever the window
// is then, unless the error was cleared or the arm cancelled meanwhile.
func (a *App) ux33Arm(threadID string, l *ux33Limit, d time.Duration) {
	l.armed = true
	time.AfterFunc(d, func() { a.update(func() { a.ux33Fire(threadID, l) }) })
}

func (a *App) ux33Fire(threadID string, l *ux33Limit) {
	ts := a.states[threadID]
	if ts == nil || !l.armed || a.ux33[threadID] != l || a.ux33Of(ts) != l || a.generating[threadID] {
		return
	}
	l.armed = false
	a.ux33Retry(ts)
}

// ux33Line is the line under the title: when the limit resets, or when
// the armed retry runs; "" for neither.
func (a *App) ux33Line(ts *threadState) string {
	l := a.ux33Of(ts)
	if l == nil || l.resetAt.IsZero() || !l.resetAt.After(ux33Now()) {
		return ""
	}
	when := fxSysTime(l.resetAt.Local())
	if l.armed {
		return i18n.T("chat.resumesAt", "Resumes at {{time}}", "time", when)
	}
	return i18n.T("chat.usageLimitResets", "Resets at {{time}}", "time", when)
}

// ux33Retry runs the failed turn again, as the card's Retry.
func (a *App) ux33Retry(ts *threadState) {
	if ts.data == nil || len(ts.data.Messages) == 0 {
		return
	}
	ts.lastError, ts.lastErrKey = "", ""
	a.retryFailedTurn(ts)
}

// retryFailedTurn runs the failed turn again. A turn that failed before
// writing its reply leaves the thread on the user's message: that message is
// answered again (regenerate from the end). Naming it as the retried message
// cut it out of the history and put the reply in its place.
func (a *App) retryFailedTurn(ts *threadState) {
	if ts.data == nil || len(ts.data.Messages) == 0 {
		return
	}
	last := &ts.data.Messages[len(ts.data.Messages)-1]
	if last.Role() == "user" {
		a.msgRegenerateEnd(ts.id)
		return
	}
	a.regenerate(ts.id, last.ID)
}
