package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestHdsFormatTargetAndUsageLimitTitle(t *testing.T) {
	prevLang := i18n.Language()
	defer i18n.SetLanguage(prevLang)

	loc := time.FixedZone("PST", -8*3600)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, loc)
	sameDay := time.Date(2026, 12, 17, 15, 0, 0, 0, loc)
	multiDay := time.Date(2026, 12, 19, 15, 0, 0, 0, loc)

	i18n.SetLanguage("en")
	if got := hdsFormatTarget(sameDay, now); got != "3:00 PM" {
		t.Errorf("en same-day target = %q, want %q", got, "3:00 PM")
	}
	if got := hdsFormatTarget(multiDay, now); got != "Dec 19, 3:00 PM" {
		t.Errorf("en multi-day target = %q, want %q", got, "Dec 19, 3:00 PM")
	}

	ulWeekly := &herdr.PaneUsageLimit{
		Message:    "You've hit your weekly limit",
		ResetAt:    multiDay.UnixMilli(),
		WindowKind: "weekly",
	}
	if got := hdcUsageLimitTitle(ulWeekly, now); got != "Weekly limit · resets Dec 19, 3:00 PM" {
		t.Errorf("en weekly title = %q, want %q", got, "Weekly limit · resets Dec 19, 3:00 PM")
	}
	if got := hdcUsageLimitTitle(&herdr.PaneUsageLimit{Message: "Monthly limit", WindowKind: "monthly"}, now); got != "Monthly limit" {
		t.Errorf("en monthly title without reset = %q", got)
	}
	if got := hdcUsageLimitTitle(&herdr.PaneUsageLimit{Message: "Limit", ResetText: "3:06 PM"}, now); got != "Usage limit reached · Resets at 3:06 PM" {
		t.Errorf("en generic title = %q", got)
	}

	i18n.SetLanguage("zh")
	if got := hdsFormatTarget(sameDay, now); got != "15:00" {
		t.Errorf("zh same-day target = %q, want %q", got, "15:00")
	}
	if got := hdsFormatTarget(multiDay, now); got != "12-19 15:00" {
		t.Errorf("zh multi-day target = %q, want %q", got, "12-19 15:00")
	}
}

func TestHdcUsageLimitResumeAtWindowFallbackAndSnapshotDecode(t *testing.T) {
	now := time.Now()
	if got := hdcUsageLimitResumeAt(&herdr.PaneUsageLimit{WindowKind: "monthly"}); got < now.Add(5*time.Hour+55*time.Minute).UnixMilli() {
		t.Errorf("monthly fallback resumeAt too short: %v", time.UnixMilli(got).Sub(now))
	}
	if got := hdcUsageLimitResumeAt(&herdr.PaneUsageLimit{WindowKind: "weekly"}); got < now.Add(115*time.Minute).UnixMilli() {
		t.Errorf("weekly fallback resumeAt too short: %v", time.UnixMilli(got).Sub(now))
	}
	if got := hdcUsageLimitResumeAt(&herdr.PaneUsageLimit{WindowKind: "daily"}); got < now.Add(25*time.Minute).UnixMilli() {
		t.Errorf("daily fallback resumeAt too short: %v", time.UnixMilli(got).Sub(now))
	}

	snap := herdr.ParseSnapshotJSON([]byte(`{
		"workspaces":[{"workspace_id":"w1","label":"app"}],
		"tabs":[{"tab_id":"t1","workspace_id":"w1","label":"Claude"}],
		"panes":[{
			"pane_id":"hc:p1","workspace_id":"w1","tab_id":"t1","agent":"claude","agent_status":"blocked",
			"usage_limit":{"message":"Weekly limit","reset_text":"Dec 19 3:00 PM","reset_at":1797721200000,"window_kind":"weekly"},
			"scheduled_resume":{"send_at":1797721230000,"text":"Continue","auto":true,"reason":"usage_limit","window_kind":"weekly"}
		}]
	}`))
	p := snap.FindPane("hc:p1")
	if p == nil || p.UsageLimit == nil || p.ScheduledResume == nil {
		t.Fatalf("expected pane with usage_limit and scheduled_resume")
	}
	if p.UsageLimit.WindowKind != "weekly" || p.ScheduledResume.WindowKind != "weekly" {
		t.Errorf("decoded window_kind = (%q, %q), want (weekly, weekly)", p.UsageLimit.WindowKind, p.ScheduledResume.WindowKind)
	}
}
