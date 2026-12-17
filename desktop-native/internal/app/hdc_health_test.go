package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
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

func TestHdcUsageLimitSwitchModelContinuesAndNormalSwitchDoesNot(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	prevSettle := hdcSwitchContinueSettle
	hdcSwitchContinueSettle = 0
	defer func() { hdcSwitchContinueSettle = prevSettle }()

	var mu sync.Mutex
	var prompts []string
	var resumes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/herdr/rpc":
			var body struct {
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Method == "agent.prompt" {
				if txt, _ := body.Params["text"].(string); txt != "" {
					mu.Lock()
					prompts = append(prompts, txt)
					mu.Unlock()
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"typed": true}})
				return
			}
			if body.Method == "pane.read" {
				_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": "Model: workbuddy-ai/deepseek-v4.1-flash"}}})
				return
			}
		case "/api/herdr/resume-now":
			var body struct {
				PaneID string `json:"pane_id"`
				Text   string `json:"text"`
				Send   bool   `json:"send"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			resumes = append(resumes, body.PaneID+":"+body.Text)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"resumed": true})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()

	a := New()
	defer a.Close()
	updates := make(chan func(), 64)
	a.post = func(fn func()) { updates <- fn }
	drain := func() {
		for {
			select {
			case fn := <-updates:
				fn()
			default:
				return
			}
		}
	}

	p := theme.Light()
	s := a.hdcSt()
	pane := herdr.ChatPane{
		ID:          "hc:pi1",
		Agent:       "pi",
		Cwd:         "/w",
		AgentStatus: "blocked",
		BlockedKind: "usage_limit",
		UsageLimit: &herdr.PaneUsageLimit{
			Message: "magpie API error (429)",
			ResetAt: time.Now().Add(96 * time.Hour).UnixMilli(),
		},
	}
	ps := &hdcPaneSt{
		key: "local:hc:pi1",
		sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", srv.URL), Pane: pane},
	}
	d := s.draft(ps.key)
	d.picker.askFor = "local\x00pi\x00/w"
	d.picker.askAt = time.Now()
	d.picker.opts = herdr.AgentLaunch{
		CurrentModel: "magpie/auto/gemini-4-neon",
		Models: []herdr.AgentModelOption{
			{ID: "magpie/workbuddy-ai/deepseek-v4.1-flash", Label: "workbuddy-ai/deepseek-v4.1-flash", Group: "magpie", HasEfforts: true, Efforts: []string{"off", "low", "high", "max"}},
			{ID: "magpie/auto/gemini-4-neon", Label: "auto/gemini-4-neon", Group: "magpie", HasEfforts: true, Efforts: []string{"off", "low", "medium", "high"}},
		},
	}

	// 1. Click "Switch model" from the usage-limit bar -> arms continueAfterPick and opens picker.
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(560).Children(func() {
			a.hdcUsageLimitBar(c, p, s, ps)
			a.hdcModelPickers(c, p, ps, d, pane, &herdr.AgentSettings{Model: "auto/gemini-4-neon"}, func() {}, nil, func(string) {})
		})
	}, 600, 500)
	tt.Frame()
	if err := tt.Click("Switch model"); err != nil {
		t.Fatalf("click Switch model: %v", err)
	}
	tt.Frame()
	if !d.picker.continueAfterPick || !d.picker.mpop.open {
		t.Fatalf("expected continueAfterPick=true and mpop.open=true, got %+v", d.picker)
	}
	if err := tt.Click("workbuddy-ai/deepseek-v4.1-flash"); err != nil {
		t.Fatalf("click target model option: %v (texts=%v)", err, tt.Texts())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		mu.Lock()
		done := len(prompts) >= 1 && len(resumes) >= 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	drain()
	mu.Lock()
	gotPrompts := append([]string(nil), prompts...)
	gotResumes := append([]string(nil), resumes...)
	mu.Unlock()
	if len(gotPrompts) != 1 || gotPrompts[0] != "/model magpie/workbuddy-ai/deepseek-v4.1-flash" {
		t.Fatalf("prompts = %v, want [/model magpie/workbuddy-ai/deepseek-v4.1-flash]", gotPrompts)
	}
	if len(gotResumes) != 1 || !strings.HasPrefix(gotResumes[0], "hc:pi1:") {
		t.Fatalf("resumes = %v, want 1 ResumeNow call for hc:pi1", gotResumes)
	}
	if d.picker.pendingModel != "magpie/workbuddy-ai/deepseek-v4.1-flash" {
		t.Fatalf("expected optimistic pendingModel to be set, got %q", d.picker.pendingModel)
	}

	// 2. A normal model switch (not from usage-limit bar) must NOT call ResumeNow.
	mu.Lock()
	prompts = nil
	resumes = nil
	mu.Unlock()
	d.picker.mpop.open = true
	d.picker.continueAfterPick = false
	tt.Frame()
	if err := tt.Click("auto/gemini-4-neon"); err != nil {
		t.Fatalf("click second model option: %v (texts=%v)", err, tt.Texts())
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		mu.Lock()
		done := len(prompts) >= 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	drain()
	mu.Lock()
	gotPrompts = append([]string(nil), prompts...)
	gotResumes = append([]string(nil), resumes...)
	mu.Unlock()
	if len(gotPrompts) != 1 || gotPrompts[0] != "/model magpie/auto/gemini-4-neon" {
		t.Fatalf("normal switch prompts = %v", gotPrompts)
	}
	if len(gotResumes) != 0 {
		t.Fatalf("normal switch must not auto-continue, got resumes=%v", gotResumes)
	}
}

func TestHdcFormatLocalTargetMultiDay(t *testing.T) {
	prevLang := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prevLang)

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	sameDay := time.Date(2026, 12, 15, 15, 6, 0, 0, time.Local)
	if got := hdcFormatLocalTarget(sameDay.UnixMilli(), now); got != "3:06 PM" {
		t.Fatalf("same-day format = %q, want 3:06 PM", got)
	}
	later := time.Date(2026, 12, 19, 12, 1, 0, 0, time.Local)
	if got := hdcFormatLocalTarget(later.UnixMilli(), now); got != "Dec 19, 12:01 PM" {
		t.Fatalf("multi-day format = %q, want Dec 19, 12:01 PM", got)
	}
}
