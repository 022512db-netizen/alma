package herdr

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// limitMenuScreen is Claude Code after a weekly limit, its menu still open
// (the screen of pane t4g that refused Resume now, 2026-12-19).
const limitMenuScreen = "⏺ EC 的内置浏览器修复，安卓和 iOS 都已上线\n\n" +
	"> /loop 轮询 Discord（DM + Alma server）\n" +
	"  ⎿  You've hit your weekly limit · resets Dec 24 at 2pm (Asia/Shanghai)\n\n" +
	"✻ Cogitated for 3s · done 6:56 PM · 2 shells still running\n" +
	"────────────────────────────────────────\n" +
	"  What do you want to do?\n\n" +
	"❯ 1. Stop and wait for limit to reset\n" +
	"  2. Wait here, then continue automatically at Dec 24 at 2pm\n" +
	"  3. Switch to usage credits\n\n" +
	"  Enter to confirm · Esc to cancel"

const limitMenuClosed = "  ⎿  You've hit your weekly limit · resets Dec 24 at 2pm (Asia/Shanghai)\n\n" +
	"────────────────────────────────────────\n❯ \n────────────────────────────────────────\n  ? for shortcuts"

const permissionScreen = "⏺ Bash(rm -rf build)\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel"

func TestLimitMenuOpen(t *testing.T) {
	if !LimitMenuOpen(limitMenuScreen) {
		t.Error("Claude's usage-limit menu not seen")
	}
	for _, s := range []string{limitMenuClosed, permissionScreen, "  1. Stop and wait for limit to reset"} {
		if LimitMenuOpen(s) {
			t.Errorf("seen in %q", s)
		}
	}
}

// TestAgentPromptClosesLimitMenu: hc refuses a message while Claude's
// usage-limit menu is open ("t4g is blocked (waiting)"), so Resume now,
// the resume scheduled for the reset and Switch model's /model all failed.
// Esc closes it and the message goes; any other question still refuses.
func TestAgentPromptClosesLimitMenu(t *testing.T) {
	term := map[string]any{"address": "t1", "pid": 199.0, "argv": []any{"zsh"},
		"foreground": map[string]any{"name": "claude", "pid": 200.0, "argv": []any{"claude"}, "cwd": "/w"}, "cols": 120.0, "rows": 40.0}
	c := map[string]any{
		"terminals": []any{term},
		"steps": []any{
			map[string]any{"call": []any{"agent.prompt", map[string]any{"target": "hc:t1", "text": "Continue"}},
				"sendError": []any{"blocked", "t1 is blocked (waiting)"}, "send": map[string]any{"started": true},
				"screens": map[string]any{"t1": []any{limitMenuScreen}},
				"onType":  map[string]any{"t1": map[string]any{"screens": []any{limitMenuClosed}}}},
			map[string]any{"call": []any{"agent.prompt", map[string]any{"target": "hc:t1", "text": "/model sonnet"}},
				"screens": map[string]any{"t1": []any{limitMenuScreen}},
				"onType":  map[string]any{"t1": map[string]any{"screens": []any{limitMenuClosed}}}},
			map[string]any{"call": []any{"agent.prompt", map[string]any{"target": "hc:t1", "text": "Continue"}},
				"sendError": []any{"blocked", "t1 is blocked (permission)"},
				"screens":   map[string]any{"t1": []any{permissionScreen}}},
		},
	}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jsonx.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	out := asList(ccall2Run(t.TempDir(), raw))
	step := func(i int) string { return jsonx.MarshalString(out[i]) }

	s0 := step(0)
	if strings.Contains(s0, `"error"`) || !strings.Contains(s0, `["type","t1","\u001b"`) || !strings.Contains(s0, `"Continue","force"]`) {
		t.Errorf("Continue under the menu: %s", s0)
	}
	s1 := step(1)
	if strings.Contains(s1, `"error"`) || !strings.Contains(s1, `["type","t1","\u001b"`) || !strings.Contains(s1, `["type","t1","/model sonnet"`) {
		t.Errorf("/model under the menu: %s", s1)
	}
	s2 := step(2)
	if !strings.Contains(s2, `"agent_blocked"`) || strings.Contains(s2, `"\u001b"`) {
		t.Errorf("a permission question must still refuse, untouched: %s", s2)
	}
}
