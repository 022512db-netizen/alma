//go:build e2e

package app

// Antigravity (agy) says "esc to cancel" under its input box all through a
// turn. The chat took it for a dialog's keys and pinned the last numbered
// list of the reply above, the agent's own suggestions, over the composer
// while the next turn ran (Discord, 2026-11-25). The working bar shows
// instead.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestE2EHdcAgySuggestionsNoQuestion(t *testing.T) {
	rule := strings.Repeat("─", 80)
	screen := strings.Join([]string{
		"      ▄▀▀▄        Antigravity CLI 1.5.10",
		"     ▀▀▀▀▀▀       Gemini 3.8 Flash (High)",
		rule,
		"> 帮我看看项目",
		"  六、当下最务实的 4 条行动建议",
		"  1. 先把 CI 跑绿",
		"  2. 补上回归测试",
		"  3. 拆分大文件",
		"  4. 更新文档",
		"",
		"> 继续",
		"⠋ Thinking...",
		rule,
		">",
		rule,
		"esc to cancel                                  auto · Gemini 3.8 Flash · high",
	}, "\n")
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Agent = "agy"
				fx.Snapshot.Panes[i].Status = "working"
			}
		}
		fx.Chats["p2"] = json.RawMessage(`{"page":{"start":0,"end":1,"items":[{"id":"u1","kind":"user","text":"继续","time":"2026-11-25T09:00:00Z"}]},"queued":[],"settings":{"cwd":"/Users/me/alma"},"home":"/Users/me"}`)
		if fx.Screens == nil {
			fx.Screens = map[string]string{}
		}
		fx.Screens["p2"] = screen
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, false)
	e.cur = "p2"
	tt := e.tt
	tt.Frame()
	e.until(t, "the message sent", func() bool { return tt.HasText("继续") })
	// The screen is read at once and every 1.5s: give it three reads.
	e.idle(3500 * time.Millisecond)
	for _, s := range []string{"六、当下最务实的 4 条行动建议", "先把 CI 跑绿", "更新文档"} {
		if tt.HasText(s) {
			t.Errorf("the reply's suggestion %q is shown as a question over the composer", s)
		}
	}
	if tt.HasText("Waiting for you") {
		t.Error("a question banner is up")
	}
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-agy-suggestions")
}
