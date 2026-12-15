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
//   - the server schedules a send, "Continue", for just after the reset
//     (a backoff when the provider gave no time); the line then reads
//     "Resumes at 3:40 PM" and "Don’t resume" cancels it. Cancelled, or
//     from an older server, "Resume at 3:40 PM" schedules it again.

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux33Limit is a thread's usage-limit state, beside its lastError.
type ux33Limit struct {
	err     string    // the lastError it belongs to
	resetAt time.Time // zero when the provider did not say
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

// ux33Resume draws the reset line's action. The server schedules a send,
// "Continue", for when the limit lifts (server-go limitresume.go): while
// the thread has one the action cancels it; otherwise, with a reset time
// ahead, it schedules one. A scheduled send lives on the server, so it
// goes out with the window closed and shows on every device.
func (a *App) ux33Resume(c *ui.Context, p *theme.Palette, ts *threadState) bool {
	l := a.ux33Of(ts)
	if l == nil {
		return false
	}
	if ss := api.ThreadScheduledSend(a.threadByID(ts.id)); ss != nil {
		if a.a1ErrAction(c, p, "resume-now", i18n.T("herdr.snooze.resumeNow", "Resume now")) {
			a.ux28Unsnooze(ts.id, true)
			a.ssSendNow(ts.id, ss)
		}
		if a.a1ErrAction(c, p, "resume", i18n.T("herdr.snooze.cancel", "Cancel snooze")) {
			a.ux28Unsnooze(ts.id, true)
			a.ssCancel(ts.id)
		}
		return true
	}
	now := ux33Now()
	if l.resetAt.IsZero() || !l.resetAt.After(now) {
		return false
	}
	when := fxSysTime(l.resetAt.Local())
	if a.a1ErrAction(c, p, "resume", i18n.T("chat.resumeAt", "Resume at {{time}}", "time", when)) {
		a.ux33Schedule(ts.id, l.resetAt.Add(ux33Margin))
	}
	return true
}

// ux33Text is the scheduled send that continues the turn (the server's
// limitResumeText).
const ux33Text = "Continue"

// ux33Margin is how long after the reset the send goes out.
const ux33Margin = 30 * time.Second

// ux33Schedule sets the thread's send for at and snoozes it until then.
func (a *App) ux33Schedule(threadID string, at time.Time) {
	c := a.client
	if c == nil {
		return
	}
	now := ux33Now()
	a.ssPatchLocal(threadID, &api.ScheduledSend{Text: ux33Text, At: at.UnixMilli(), CreatedAt: now.UnixMilli()})
	if at.After(now) {
		a.sbPatchMeta(threadID, map[string]any{
			"snoozedUntil": at.UTC().Format(time.RFC3339),
			"snoozedAt":    now.UTC().Format(time.RFC3339),
			"snoozeReason": "usage_limit",
		})
		a.ux28Arm(at)
	}
	go func() {
		if _, err := c.SetScheduledSend(a.ctx, threadID, ux33Text, at, ""); err != nil {
			a.update(func() {
				a.showError(err.Error())
				a.fetchThreads()
			})
		}
	}()
}

// ux33Line is the line under the title: when the turn continues, or when
// the limit resets; "" for neither.
func (a *App) ux33Line(ts *threadState) string {
	l := a.ux33Of(ts)
	if l == nil {
		return ""
	}
	if s := api.ThreadScheduledSend(a.threadByID(ts.id)); s != nil {
		now := ux33Now()
		at := s.Time()
		if at.After(now) {
			return i18n.T("herdr.health.snoozedResumesIn", "Snoozed · resumes in {{in}} ({{time}})", "in", snoozeCountdown(at, now), "time", fxSysTime(at.Local()))
		}
		return i18n.T("chat.resumesAt", "Resumes at {{time}}", "time", fxSysTime(at.Local()))
	}
	if l.resetAt.IsZero() || !l.resetAt.After(ux33Now()) {
		return ""
	}
	return i18n.T("chat.usageLimitResets", "Resets at {{time}}", "time", fxSysTime(l.resetAt.Local()))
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
