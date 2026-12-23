package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ui.botDMChatView: a bot's DM draws in the chat list — tool steps and all —
// instead of the bubbles, a room keeps the bubbles, and the bot row's menu
// goes there and back (Discord: Taichi94).
func TestBotDMChatView(t *testing.T) {
	if !slices.Contains(settingsResetPaths["ui"], botDMChatViewPath) {
		t.Fatalf("%q missing from settingsResetPaths[ui]", botDMChatViewPath)
	}
	at := time.Date(2026, 12, 23, 5, 1, 0, 0, time.UTC)
	for _, dark := range []bool{false, true} {
		a, ts := botIMDMFixture(t,
			botIMMsgAt(t, "u1", "user", at, map[string]any{"type": "text", "text": "which layout reads best?"}),
			botIMMsgAt(t, "b1", "assistant", at.Add(time.Minute),
				map[string]any{"type": "tool-Bash", "toolCallId": "t1", "state": "output-available",
					"input": map[string]any{"command": "ls layouts"}, "output": "a b c"},
				map[string]any{"type": "text", "text": "Three layouts, the second one reads best."}),
		)
		a.settingsTree = map[string]any{"ui": map[string]any{"chatWidth": "wide"}}
		a.current = ts.id
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Grow(1).Background(p.Background).Children(func() { a.chatOrBotIM(c, p, ts) })
		}, 760, 420)
		tt.SetScale(2)
		tt.SetDark(dark)
		botIMPump(tt)
		reply := "Three layouts, the second one reads best."
		if !tt.HasText(reply) || a.bots.imW[ts.id] == 0 {
			t.Fatalf("dark=%v: the DM did not open as bubbles: %q", dark, tt.Texts())
		}
		if l, _ := a.botDMViewLabel(); l != i18n.T("bots.sidebar.viewChat", "") {
			t.Fatalf("menu offers %q", l)
		}
		assistant := &ts.data.Messages[1]
		if !a.botIMRegenerates(ts.id, assistant) {
			t.Fatal("a bubble DM's reply takes Regenerate in its menu")
		}
		name := map[bool]string{false: "light", true: "dark"}[dark]
		botIMShot(t, tt, "bot-dm-view-bubbles-"+name+".png")

		a.botDMSetChatView(true)
		delete(a.bots.imW, ts.id)
		botIMPump(tt)
		if a.botIMThread(ts.id) || a.bots.imW[ts.id] != 0 {
			t.Fatalf("dark=%v: the DM still draws bubbles", dark)
		}
		if !tt.HasText(reply) {
			t.Fatalf("dark=%v: the reply is missing in the chat view: %q", dark, tt.Texts())
		}
		if a.botIMRegenerates(ts.id, assistant) {
			t.Fatal("the chat view's toolbar has Regenerate; the menu repeats it")
		}
		if got := a.settingsTree["ui"].(map[string]any)["chatWidth"]; got != "wide" {
			t.Fatalf("the switch lost another UI setting: %v", got)
		}
		if l, _ := a.botDMViewLabel(); l != i18n.T("bots.sidebar.viewBubbles", "") {
			t.Fatalf("menu offers %q", l)
		}
		botIMShot(t, tt, "bot-dm-view-chat-"+name+".png")

		a.botDMSetChatView(false)
		botIMPump(tt)
		if !a.botIMThread(ts.id) || a.bots.imW[ts.id] == 0 {
			t.Fatalf("dark=%v: the DM did not go back to bubbles", dark)
		}
	}

	a, ts, _, room := botRoomFixture(t)
	a.settingsTree = map[string]any{"ui": map[string]any{botDMChatViewKey: true}}
	if !a.botIMThread(room) || a.botIMThread(ts.id+"-other") {
		t.Fatal("a room keeps the bubbles, an ordinary chat never has them")
	}
}
