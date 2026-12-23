package app

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// botIMDMFixture is a bot DM holding msgs.
func botIMDMFixture(t *testing.T, msgs ...api.Message) (*App, *threadState) {
	t.Helper()
	dm := "th_bot_dm_acts"
	a := New()
	a.botsEnsureMaps()
	a.bots.bots = []api.BotProfile{{ID: "designer", Slug: "designer", Name: "Designer", Color: "#c084fc",
		DmThreadID: &dm, Enabled: true}}
	t.Cleanup(a.Close)
	ts := a.state(dm)
	ts.data = &api.ThreadWithMessages{Thread: api.Thread{ID: dm, Title: "Designer"}, Messages: msgs}
	return a, ts
}

// TestBotIMTrailingBlankLines: a reply ending in "\n\n" — as DeepSeek's do —
// draws its bubble as tall as the same words without them. Before, the
// bubble kept two blank lines under the text (yetone 2026-12-22).
func TestBotIMTrailingBlankLines(t *testing.T) {
	at := time.Date(2026, 12, 22, 1, 25, 0, 0, time.UTC)
	height := func(text string) float64 {
		a, ts := botIMDMFixture(t,
			botIMMsgAt(t, "b1", "assistant", at, map[string]any{"type": "text", "text": text}),
			botIMMsgAt(t, "b2", "assistant", at.Add(time.Hour), map[string]any{"type": "text", "text": "next"}),
		)
		tt := botIMTester(t, a, ts, true, false, 420)
		botIMPump(tt)
		for _, s := range tt.Texts() {
			if s != strings.TrimSpace(s) {
				t.Errorf("a bubble draws %q with its blank lines", s)
			}
		}
		ls := a.botIMListState(ts.id)
		return ls.RowOffset(1) - ls.RowOffset(0)
	}
	for _, words := range []string{"我是 Designer，平时帮你梳理流程 😪", "Hey! **can't** sleep?"} {
		plain, padded := height(words), height(words+"\n\n")
		if plain <= 0 || padded != plain {
			t.Errorf("%q: row %.1f tall with the trailing blank lines, %.1f without", words, padded, plain)
		}
	}
}

// TestBotIMBubbleActions: a bubble answers the pointer — on hover its
// toolbar offers Reply and Copy, a right click offers the same, Reply puts
// the message in the composer's reply strip, and a reply shows the message
// it answers at its top.
func TestBotIMBubbleActions(t *testing.T) {
	at := time.Date(2026, 12, 22, 1, 25, 0, 0, time.UTC)
	words := "Hey! It's past 1am — can't sleep?"
	for _, dark := range []bool{false, true} {
		reply := botIMMsgAt(t, "u1", "user", at.Add(time.Minute), map[string]any{"type": "text", "text": "keep going"})
		rt, _ := json.Marshal(map[string]any{"messageId": "b1", "threadId": "th_bot_dm_acts", "role": "assistant", "excerpt": "Hey! It's past 1am"})
		reply.Metadata = api.Meta{Extra: map[string]json.RawMessage{"replyTo": rt}}
		a, ts := botIMDMFixture(t,
			botIMMsgAt(t, "b1", "assistant", at, map[string]any{"type": "text", "text": words + "\n\n"}),
			reply,
		)
		tt := botIMTester(t, a, ts, dark, false, 420)
		botIMPump(tt)

		// The reply carries its quote: who wrote the original and its words.
		if !tt.HasText("Designer") || !tt.HasText("Hey! It's past 1am") {
			t.Errorf("dark=%v: the reply's quote is missing: %q", dark, tt.Texts())
		}

		r, ok := tt.Find(words)
		if !ok {
			t.Fatalf("dark=%v: bubble %q missing: %q", dark, words, tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		botIMPump(tt)
		botIMShot(t, tt, map[bool]string{false: "bot-im-actions-light.png", true: "bot-im-actions-dark.png"}[dark])

		copyLabel := i18n.T("chat.messageMenu.copy", "Copy")
		if err := tt.Click(copyLabel); err != nil {
			t.Fatalf("dark=%v: no Copy beside the bubble: %v", dark, err)
		}
		botIMPump(tt)
		if got := tt.Clipboard(); got != words {
			t.Errorf("dark=%v: Copy wrote %q, want %q", dark, got, words)
		}

		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		botIMPump(tt)
		if err := tt.Click(i18n.T("chat.reply.action", "Reply")); err != nil {
			t.Fatalf("dark=%v: no Reply beside the bubble: %v", dark, err)
		}
		botIMPump(tt)
		if p := a.n3aS().pending[ts.id]; p == nil || p.MessageID != "b1" {
			t.Errorf("dark=%v: Reply left the composer's reply at %+v, want b1", dark, p)
		}
		delete(a.n3aS().pending, ts.id)

		// The right click: Reply and Copy.
		tt.SetClipboard("")
		if err := tt.RightClick(words); err != nil {
			t.Fatal(err)
		}
		menu := strings.Join(tt.Menu(), "|")
		if !strings.Contains(menu, i18n.T("chat.reply.action", "Reply")) || !strings.Contains(menu, copyLabel) {
			t.Fatalf("dark=%v: right-click menu %q", dark, menu)
		}
		if err := tt.ChooseMenuItem(copyLabel); err != nil {
			t.Fatal(err)
		}
		botIMPump(tt)
		if got := tt.Clipboard(); got != words {
			t.Errorf("dark=%v: the menu's Copy wrote %q, want %q", dark, got, words)
		}
		if err := tt.RightClick(words); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(i18n.T("chat.reply.action", "Reply")); err != nil {
			t.Fatal(err)
		}
		botIMPump(tt)
		if p := a.n3aS().pending[ts.id]; p == nil || p.MessageID != "b1" {
			t.Errorf("dark=%v: the menu's Reply left %+v, want b1", dark, p)
		}
	}
}

// TestBotIMMoreMenu: a bubble's More opens the chat list's own menu — copy
// as Markdown or plain text, branch, delete — and, on a bot's reply in its
// DM, Regenerate; the toolbar stays while the menu is open (Discord:
// Taichi94, whose bot chats offered only Reply and Copy).
func TestBotIMMoreMenu(t *testing.T) {
	at := time.Date(2026, 12, 23, 1, 25, 0, 0, time.UTC)
	words, mine := "Three layouts, the second one reads best.", "which layout reads best?"
	regen := a1RegenLabel(false)
	branch := i18n.T("chat.messageMenu.createBranch", "Create Branch")
	dedupe := i18n.T("chat.dedupeReplies.menu", "Remove duplicate replies")
	open := func(a *App, ts *threadState, tt *ui.Tester, id, text string) {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("bubble %q missing: %q", text, tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		botIMPump(tt)
		// Every row keeps its (unseen) toolbar: the More beside this bubble.
		more, off := ui.Rect{}, float32(math.MaxFloat32)
		for _, b := range tt.FindAll(i18n.T("chat.messageMenu.more", "More")) {
			if d := float32(math.Abs(float64(b.Y + b.H/2 - r.Y - r.H/2))); d < off {
				more, off = b, d
			}
		}
		if more.W == 0 {
			t.Fatalf("no More beside %q", text)
		}
		tt.ClickAt(more.X+more.W/2, more.Y+more.H/2)
		botIMPump(tt)
		if a.msgMenu != id {
			t.Fatalf("More opened %q's menu, want %q", a.msgMenu, id)
		}
	}
	for _, dark := range []bool{false, true} {
		a, ts := botIMDMFixture(t,
			botIMMsgAt(t, "u1", "user", at, map[string]any{"type": "text", "text": mine}),
			botIMMsgAt(t, "b1", "assistant", at.Add(time.Minute), map[string]any{"type": "text", "text": words}),
		)
		a.models = []api.Model{{ID: "m", ProviderID: "p", Name: "m"}}
		a.defaultModel = "p:m"
		tt := botIMTester(t, a, ts, dark, false, 640)
		botIMPump(tt)

		open(a, ts, tt, "b1", words)
		// The pointer leaves for the menu: it stays, and its toolbar too.
		tt.Move(2, 2)
		botIMPump(tt)
		for _, want := range []string{
			i18n.T("chat.messageMenu.copyAsMarkdown", "Copy as Markdown"),
			i18n.T("chat.messageMenu.copyAsPlainText", "Copy as Plain Text"),
			branch, regen, dedupe,
		} {
			if !tt.HasText(want) {
				t.Errorf("dark=%v: the menu lacks %q: %q", dark, want, tt.Texts())
			}
		}
		botIMShot(t, tt, map[bool]string{false: "bot-im-more-light.png", true: "bot-im-more-dark.png"}[dark])
		a.msgMenu = ""
		botIMPump(tt)

		// Your own message: the same menu without Regenerate.
		open(a, ts, tt, "u1", mine)
		if !tt.HasText(branch) || tt.HasText(regen) {
			t.Errorf("dark=%v: your message's menu: %q", dark, tt.Texts())
		}
		a.msgMenu = ""
		botIMPump(tt)
	}

	// A room: whoever takes the floor answers next, and two replies to one
	// message are two bots' answers.
	a, ts := botIMDMFixture(t,
		botIMMsgAt(t, "u1", "user", at, map[string]any{"type": "text", "text": mine}),
		botIMMsgAt(t, "b1", "assistant", at.Add(time.Minute), map[string]any{"type": "text", "text": words}),
	)
	a.models = []api.Model{{ID: "m", ProviderID: "p", Name: "m"}}
	a.defaultModel = "p:m"
	a.bots.bots[0].DmThreadID = nil
	a.bots.rooms = []api.BotRoom{{ThreadID: ts.id, Title: "Design"}}
	tt := botIMTester(t, a, ts, false, false, 640)
	botIMPump(tt)
	open(a, ts, tt, "b1", words)
	if !tt.HasText(branch) || tt.HasText(regen) || tt.HasText(dedupe) {
		t.Errorf("a room's menu: %q", tt.Texts())
	}
}
