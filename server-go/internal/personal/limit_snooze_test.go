package personal

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type toggleHost struct {
	textHost
	autoResume bool
}

func (h toggleHost) AutoResumeUsageLimit(context.Context) bool { return h.autoResume }

func TestPersonalAgentSnoozesOnUsageLimitAndRecovers(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","reportResults":true}}`)
	th := toggleHost{textHost: textHost{h}, autoResume: true}
	a.host = th

	s := &Service{Agent: a}
	code, _ := serve(t, s, "POST", "/api/personal/dispatch", `{"title":"Audit PR","task":"Check PR"}`)
	if code != 200 {
		t.Fatalf("dispatch status %d", code)
	}
	waitFor(t, h, func() bool { return len(h.turns) == 1 })
	runID := sv(a.st.runs[0], "id")

	// 1. Recoverable 429 moves run to "waiting" with snoozedUntil/snoozeReason instead of failing.
	a.ThreadEvent(context.Background(), "generation_error", obj(
		"threadId", "bg1",
		"error", "Usage limit reached",
		"details", obj("statusCode", float64(429), "resetAt", "2026-11-12T12:00:00Z"),
	))
	run := a.GetRun(runID)
	if run.Val("status") != "waiting" || run.Val("snoozeReason") != "usage_limit" || run.Val("snoozedUntil") != "2026-11-12T12:00:00Z" {
		t.Fatalf("expected waiting snoozed run, got %s", jsonx.MarshalString(run))
	}

	// 2. Completion clears snooze metadata and finishes the run cleanly.
	a.ThreadEvent(context.Background(), "generation_completed", obj("threadId", "bg1", "assistantMessageId", "m1"))
	run = a.GetRun(runID)
	if run.Val("status") != "done" || run.Has("snoozedUntil") || run.Has("snoozeReason") {
		t.Fatalf("expected done run with snooze cleared, got %s", jsonx.MarshalString(run))
	}
}

func TestPersonalAgentFailsWhenBillingOrDisabled(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","reportResults":true}}`)
	a.host = toggleHost{textHost: textHost{h}, autoResume: false}

	s := &Service{Agent: a}
	code, _ := serve(t, s, "POST", "/api/personal/dispatch", `{"title":"Task","task":"Run"}`)
	if code != 200 {
		t.Fatalf("dispatch status %d", code)
	}
	waitFor(t, h, func() bool { return len(h.turns) == 1 })
	runID := sv(a.st.runs[0], "id")

	// Disabled auto-resume fails immediately on 429.
	a.ThreadEvent(context.Background(), "generation_error", obj(
		"threadId", "bg1",
		"error", "Usage limit reached",
		"details", obj("statusCode", float64(429), "resetAt", "2026-11-12T12:00:00Z"),
	))
	run := a.GetRun(runID)
	if run.Val("status") != "failed" {
		t.Fatalf("expected failed run when auto-resume disabled, got %s", jsonx.MarshalString(run))
	}

	// Billing exhaustion without resetAt is never recoverable.
	if rec, _ := personalLimitInfo(obj("details", obj("code", "insufficient_quota"))); rec {
		t.Fatalf("billing quota without reset must not be recoverable")
	}
}
