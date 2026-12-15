package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestHdcUsageLimitBarRendersAndOpensPicker(t *testing.T) {
	a := &App{}
	p := theme.Light()
	s := a.hdcSt()
	resetAt := time.Now().Add(40 * time.Minute).UnixMilli()
	pane := herdr.ChatPane{
		ID:          "hc:p1",
		Agent:       "codex",
		AgentStatus: "blocked",
		BlockedKind: "usage_limit",
		UsageLimit: &herdr.PaneUsageLimit{
			Message:   "You've hit your usage limit. Try again at 3:06 PM.",
			ResetText: "3:06 PM",
			ResetAt:   resetAt,
		},
	}
	ps := &hdcPaneSt{
		key: "local:hc:p1",
		sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1"), Pane: pane},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Children(func() {
			a.hdcUsageLimitBar(c, p, s, ps)
		})
	}, 600, 220)
	tt.Frame()
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "3:06 PM") || !tt.HasText("Switch model") {
		t.Fatalf("usage limit bar missing expected actions/reset time: %s", joined)
	}
	if err := tt.Click("Switch model"); err != nil {
		t.Fatalf("click Switch model: %v", err)
	}
	tt.Frame()
	if !s.draft(ps.key).picker.mpop.open {
		t.Errorf("clicking Switch model should open the composer model picker")
	}
	if !s.draft(ps.key).picker.continueAfterPick {
		t.Errorf("clicking Switch model from usage-limit bar should arm continueAfterPick")
	}
}

func TestHdcCheckedModelMatchesMultiSlashGatewayIDs(t *testing.T) {
	launch := herdr.AgentLaunch{
		CurrentModel: "magpie/auto/gemini-4-neon",
		Models: []herdr.AgentModelOption{
			{
				ID:         "magpie/workbuddy-ai/deepseek-v4.1-flash",
				Label:      "workbuddy-ai/deepseek-v4.1-flash",
				Group:      "magpie",
				HasEfforts: true,
				Efforts:    []string{"off", "low", "high", "max"},
			},
			{
				ID:         "openrouter/deepseek/deepseek-chat",
				Label:      "deepseek/deepseek-chat",
				Group:      "openrouter",
				HasEfforts: true,
				Efforts:    []string{},
			},
		},
	}
	checked := hdcCheckedModel(launch, &herdr.AgentSettings{}, "workbuddy-ai/deepseek-v4.1-flash", false)
	if checked != "magpie/workbuddy-ai/deepseek-v4.1-flash" {
		t.Fatalf("hdcCheckedModel = %q, want magpie/workbuddy-ai/deepseek-v4.1-flash", checked)
	}
	levels := launch.Levels(checked, herdr.PiEfforts)
	if strings.Join(levels, ",") != "off,low,high,max" {
		t.Fatalf("Levels = %v, want [off low high max]", levels)
	}
	// Non-reasoning multi-slash model also matches and hides thinking picker.
	checkedChat := hdcCheckedModel(launch, &herdr.AgentSettings{}, "deepseek/deepseek-chat", false)
	if checkedChat != "openrouter/deepseek/deepseek-chat" {
		t.Fatalf("hdcCheckedModel chat = %q", checkedChat)
	}
	if lv := launch.Levels(checkedChat, herdr.PiEfforts); len(lv) != 0 {
		t.Fatalf("expected empty levels for non-reasoning model, got %v", lv)
	}
}

func TestHdcDisconnectedBarShowsResumeAndDraftSend(t *testing.T) {
	a := &App{}
	p := theme.Light()
	s := a.hdcSt()
	pane := herdr.ChatPane{
		ID:          "hc:t2x",
		Agent:       "codex",
		AgentStatus: "blocked",
		BlockedKind: "disconnected",
		Disconnected: &herdr.PaneDisconnected{
			Agent:     "codex",
			SessionID: "019a5e2c",
			Command:   "codex resume 019a5e2c",
			Reason:    "Disconnected from this task. Any running work continues.",
		},
	}
	ps := &hdcPaneSt{
		key: "local:hc:t2x",
		sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1"), Pane: pane},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Children(func() {
			a.hdcDisconnectedBar(c, p, s, ps, func() {})
		})
	}, 600, 220)
	tt.Frame()
	if !tt.HasText("Codex disconnected") || !tt.HasText("Resume Codex") {
		t.Fatalf("disconnected bar missing expected title/resume button: %v", tt.Texts())
	}
	// With a typed draft, the button offers Resume & Send.
	s.draft(ps.key).text = "keep going"
	tt.Frame()
	if !tt.HasText("Resume & Send") {
		t.Fatalf("expected Resume & Send when draft is present: %v", tt.Texts())
	}
}

func TestHdcUsageLimitBarSnoozedCountdownAndManualSnoozeBar(t *testing.T) {
	a := &App{}
	p := theme.Light()
	s := a.hdcSt()
	sendAt := time.Now().Add(45 * time.Minute).UnixMilli()

	// 1. Usage-limit bar with an active auto-snooze shows countdown + Resume now + Cancel snooze.
	pane := herdr.ChatPane{
		ID:          "hc:p1",
		Agent:       "codex",
		AgentStatus: "blocked",
		BlockedKind: "usage_limit",
		UsageLimit: &herdr.PaneUsageLimit{
			Message:   "You've hit your usage limit.",
			ResetText: "3:06 PM",
			ResetAt:   sendAt - 30_000,
		},
		ScheduledResume: &herdr.PaneScheduledResume{
			SendAt: sendAt,
			Text:   "Continue",
			Auto:   true,
			Reason: "usage_limit",
		},
	}
	ps := &hdcPaneSt{
		key: "local:hc:p1",
		sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1"), Pane: pane},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Children(func() {
			a.hdcUsageLimitBar(c, p, s, ps)
		})
	}, 600, 220)
	tt.Frame()
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "45m") || !tt.HasText("Resume now") || !tt.HasText("Cancel snooze") {
		t.Fatalf("snoozed usage limit bar missing countdown or controls: %s", joined)
	}

	// 2. Manual snooze bar (no UsageLimit) shows Wake now + Cancel snooze.
	manualPane := herdr.ChatPane{
		ID:          "hc:p2",
		Agent:       "claude",
		AgentStatus: "idle",
		ScheduledResume: &herdr.PaneScheduledResume{
			SendAt: sendAt,
			Reason: "manual",
		},
	}
	ps2 := &hdcPaneSt{
		key: "local:hc:p2",
		sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1"), Pane: manualPane},
	}
	tt2 := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Children(func() {
			a.hdcSnoozedBar(c, p, s, ps2)
		})
	}, 600, 220)
	tt2.Frame()
	joined2 := strings.Join(tt2.Texts(), " | ")
	if !strings.Contains(joined2, "45m") || !tt2.HasText("Wake now") || !tt2.HasText("Cancel snooze") {
		t.Fatalf("manual snooze bar missing countdown or controls: %s", joined2)
	}
}
