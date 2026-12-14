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
