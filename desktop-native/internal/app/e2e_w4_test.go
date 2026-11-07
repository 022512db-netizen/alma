//go:build e2e

package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// w4: the message card and composer gaps of audit/chat.md.

const w4Dot = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

// w4Msg is the thread's row id as the app holds it.
func w4Msg(t *testing.T, h *n2Harness, id string) *api.Message {
	t.Helper()
	ts := h.a.state(h.main)
	if ts == nil || ts.data == nil {
		t.Fatal("no thread state")
	}
	for i := range ts.data.Messages {
		if ts.data.Messages[i].ID == id {
			return &ts.data.Messages[i]
		}
	}
	t.Fatalf("no row %s", id)
	return nil
}

func w4HasSub(tt *ui.Tester, sub string) bool {
	for _, s := range tt.Texts() {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// w4CopyBelow is the toolbar Copy nearest under y.
func w4CopyBelow(tt *ui.Tester, y float32) (ui.Rect, bool) {
	var best ui.Rect
	found := false
	for _, r := range tt.FindAll("Copy") {
		if r.Y > y && (!found || r.Y < best.Y) {
			best, found = r, true
		}
	}
	return best, found
}

// TestE2EW4Card: the team author header, skill badges and typed paths in
// the user bubble, the AttemptCompletion answer in Copy / Reference, no
// Copy for a text-less reply, no Usage item without usage, the live-turn
// test behind Delete, the TTS download toasts and remote_host_status.
func TestE2EW4Card(t *testing.T) {
	h := n2Setup(t)
	defer h.a.Close()
	mt := h.mt
	team := n3aInject(t, h.base, h.main, "user", n3aText("Can we ship the release today?"))
	n3aSetMeta(t, h, team, "teamAuthor", map[string]any{"name": "Mina Park"})
	n3aSetMeta(t, h, team, "quote", "The build is green on all three platforms.")
	skill := n3aInject(t, h.base, h.main, "user", n3aText("Use <pdf> to summarize /Users/me/Books/dune.pdf, then `/Users/me/Books/notes.md`."))
	n3aSetMeta(t, h, skill, "slashSelectedSkills", []map[string]any{{"id": "s1", "name": "pdf"}})
	plain := n3aInject(t, h.base, h.main, "assistant", n3aText("Plain answer without usage."))
	n3aInject(t, h.base, h.main, "user", n3aText("Wrap it up"))
	done := n3aInject(t, h.base, h.main, "assistant", []any{map[string]any{
		"type": "tool-AttemptCompletion", "toolCallId": "c1", "state": "output-available",
		"input": map[string]any{"result": "Shipped the fix to main."}, "output": map[string]any{},
	}})
	empty := n3aInject(t, h.base, h.main, "assistant", []any{map[string]any{
		"type": "tool-Glob", "toolCallId": "c2", "state": "output-available",
		"input": map[string]any{"pattern": "**/*.go"}, "output": "a.go\nb.go",
	}})
	n3aOpen(h, "Plain answer without usage.")

	// Team author header with the quote.
	h.until("team header", 5*time.Second, func() bool { return mt.HasText("Mina Park") })
	if !w4HasSub(mt, "The build is green") {
		t.Fatalf("no team quote; texts %q", mt.Texts())
	}
	// Skill badge + path links.
	src := h.a.w4UserLinks(w4Msg(t, h, skill), "Use <pdf> to summarize /Users/me/Books/dune.pdf, then `/Users/me/Books/notes.md`.")
	if !strings.Contains(src, "("+w4SkillScheme+"pdf)") || !strings.Contains(src, "("+w4PathScheme) || !strings.Contains(src, "`/Users/me/Books/notes.md`") {
		t.Fatalf("user links %q", src)
	}
	for _, s := range []string{"https://x.dev/a/b.pdf", "and/or", "/api/users"} {
		if rs := w4SplitPaths(s); len(rs) != 0 {
			t.Fatalf("%q has paths %v", s, rs)
		}
	}
	if rs := w4SplitPaths(`see C:\Users\me\book.pdf。`); len(rs) != 1 {
		t.Fatalf("drive path %v", rs)
	}
	if mt.HasText("<pdf>") {
		t.Fatal("the skill token shows as text")
	}
	pr := n3aFind(t, mt, "Mina Park")
	mt.Move(pr.X, pr.Y)
	h.shotBoth(mt, "w4-card-user", nil)

	// Copy carries the completion answer.
	dr := n3aFind(t, mt, "Shipped the fix to main.")
	mt.Move(dr.X+20, dr.Y+dr.H/2)
	h.settle(300 * time.Millisecond)
	cr, ok := w4CopyBelow(mt, dr.Y)
	if !ok {
		t.Fatalf("no Copy under the completion; texts %q", mt.Texts())
	}
	mt.ClickAt(d6Center(cr))
	h.settle(200 * time.Millisecond)
	if got := mt.Clipboard(); got != "Shipped the fix to main." {
		t.Fatalf("clipboard %q", got)
	}
	// No Copy for the tool-only reply: none under the completion's own.
	if r, ok := w4CopyBelow(mt, cr.Y+4); ok && r.Y < 800-140 {
		t.Fatalf("a Copy at %v under the completion's (the text-less reply has one)", r)
	}
	if n3aPlainText(w4Msg(t, h, empty)) != "" {
		t.Fatal("the tool-only reply has text")
	}
	h.shotBoth(mt, "w4-card-completion", func() { mt.Move(dr.X+20, dr.Y+dr.H/2) })

	// Reference label: the completion text; blocks and @[…] markup gone.
	if s := w4RefLabelSource(w4Msg(t, h, done)); s != "Shipped the fix to main." {
		t.Fatalf("ref label %q", s)
	}
	mk := &api.Message{}
	mk.Message.Parts = []api.Part{{Type: "text", Text: "<appshot app=\"X\">secret window text</appshot>\nSee @[notes](alma://thread/t1/message/m1) now"}}
	if s := w4RefLabelSource(mk); strings.Contains(s, "appshot") || strings.Contains(s, "@[") || !strings.Contains(s, "See @notes now") { // stripInlineReferences renders @label
		t.Fatalf("ref label %q", s)
	}

	// The More menu of a reply without usage has no Usage item.
	plr := n3aFind(t, mt, "Plain answer without usage.")
	mt.Move(plr.X+20, plr.Y+plr.H/2)
	h.settle(300 * time.Millisecond)
	var more ui.Rect
	for _, r := range mt.FindAll("More") {
		if r.Y > plr.Y && (more.W == 0 || r.Y < more.Y) {
			more = r
		}
	}
	if more.W == 0 {
		t.Fatal("no More button")
	}
	usage0 := len(mt.FindAll("Usage")) // elsewhere on the page
	mt.ClickAt(d6Center(more))
	h.until("menu", 3*time.Second, func() bool { return h.a.msgMenu == plain })
	h.settle(300 * time.Millisecond)
	if n := len(mt.FindAll("Usage")); n != usage0 || len(msgUsageRows(w4Msg(t, h, plain))) != 0 {
		t.Fatalf("Usage item without usage: %d → %d, rows %v, at %v", usage0, n, msgUsageRows(w4Msg(t, h, plain)), mt.FindAll("Usage"))
	}
	h.shotBoth(mt, "w4-card-menu", nil)
	mt.Key(0, ui.KeyEscape)
	h.settle(300 * time.Millisecond)
	h.a.msgMenu = ""

	// Delete stops the reply only for rows of the live turn.
	ts := h.a.state(h.main)
	h.a.generating[h.main] = true
	if h.a.w4InLiveTurn(ts, team) || !h.a.w4InLiveTurn(ts, done) {
		t.Fatal("live turn: an old row is in it, or the last is not")
	}
	h.a.generating[h.main] = false

	// remote_host_status updates the host badge state.
	b, _ := json.Marshal(map[string]any{"hostId": "h1", "status": map[string]any{"state": "error", "error": "unreachable"}})
	h.a.handleEvent(api.Event{Type: "remote_host_status", Data: b})
	if w := h.a.cmpWs(); w.hostState["h1"] != "error" || w.hostErr["h1"] != "unreachable" {
		t.Fatalf("host state %q %q", w.hostState["h1"], w.hostErr["h1"])
	}

	// TTS download toasts in the main window.
	mt.Move(1200, 200)
	h.a.w4TtsHandle(api.TTSEvent{Type: "download-progress", Lang: "en", Downloaded: 42e6, Total: 120e6, BytesPerSec: 3.2e6})
	h.until("tts toast", 3*time.Second, func() bool { return w4HasSub(mt, "35%") })
	h.shotBoth(mt, "w4-tts-progress", nil)
	h.a.w4TtsHandle(api.TTSEvent{Type: "download-progress", Lang: "en", Downloaded: 120e6, Total: 120e6})
	h.until("preparing", 3*time.Second, func() bool { return w4HasSub(mt, "Preparing") })
	h.shotBoth(mt, "w4-tts-preparing", nil)
	h.a.w4TtsHandle(api.TTSEvent{Type: "model-ready", Lang: "en"})
	h.until("ready", 3*time.Second, func() bool { return w4HasSub(mt, "voice is ready") })
	h.shotBoth(mt, "w4-tts-ready", nil)
	h.a.w4TtsHandle(api.TTSEvent{Type: "model-error", Lang: "zh", Message: "network down"})
	h.until("failed", 3*time.Second, func() bool { return w4HasSub(mt, "download failed") && mt.HasText("network down") })
	h.shotBoth(mt, "w4-tts-error", nil)
}

// TestE2EW4Edit: Edit puts the bubble's attachments back in the composer
// and the resend keeps them; the grip resizes the textarea within 64–280.
func TestE2EW4Edit(t *testing.T) {
	h := n2Setup(t)
	defer h.a.Close()
	mt := h.mt
	u := n3aInject(t, h.base, h.main, "user", []any{
		map[string]any{"type": "text", "text": "Describe this picture"},
		map[string]any{"type": "file", "mediaType": "image/png", "url": w4Dot, "filename": "dot.png"},
	})
	n3aInject(t, h.base, h.main, "assistant", n3aText("It is a single dot."))
	n3aOpen(h, "It is a single dot.")

	h.a.msgStartEdit(h.main, w4Msg(t, h, u))
	h.settle(300 * time.Millisecond)
	if n := len(h.a.cmp.atts[h.main]); n != 1 {
		t.Fatalf("edit attachments %d", n)
	}
	h.until("chip", 3*time.Second, func() bool { return mt.HasText("dot.png") })
	h.shotBoth(mt, "w4-edit-atts", nil)

	// The grip: drag up 150 from the height (44 without one), then past
	// 280, clamped there.
	gr := w4Grips[h.a].rect
	if gr.H < 4 || gr.W < 100 {
		t.Fatalf("grip box %v", gr)
	}
	if !h.a.qwQuickChat() {
		mt.Move(gr.X+gr.W/2, gr.Y+gr.H/2)
		h.settle(200 * time.Millisecond)
		if mt.Cursor() != ui.CursorResizeNS {
			t.Fatalf("grip cursor %v", mt.Cursor())
		}
	}
	from := float32(sxResetToH)
	if st := h.a.cmp.sxEdit; st.key == h.main && st.phase == 2 {
		from = st.h // Edit's adjustToContent height
	}
	gx, gy := gr.X+gr.W/2, gr.Y+gr.H/2
	mt.Press(gx, gy)
	for i := 1; i <= 15; i++ {
		mt.Move(gx, gy-float32(i)*10)
		h.settle(16 * time.Millisecond)
	}
	mt.Release(gx, gy-150)
	h.settle(300 * time.Millisecond)
	if st := h.a.cmp.sxEdit; st.phase != 2 || st.h < from+135 || st.h > from+151 {
		t.Fatalf("grip height after 150 up %+v", st)
	}
	gr = w4Grips[h.a].rect
	gx, gy = gr.X+gr.W/2, gr.Y+gr.H/2
	mt.Press(gx, gy)
	for i := 1; i <= 20; i++ {
		mt.Move(gx, gy-float32(i)*10)
		h.settle(16 * time.Millisecond)
	}
	mt.Release(gx, gy-200)
	h.settle(300 * time.Millisecond)
	st := h.a.cmp.sxEdit
	t.Logf("grip height %+v", st)
	if st.phase != 2 || st.h != w4GripMaxH {
		t.Fatalf("grip height %+v", st)
	}
	h.shotBoth(mt, "w4-grip", nil)

	if !h.a.msgResendEdit("Describe this picture again") {
		t.Fatal("resend refused")
	}
	h.until("resent", 20*time.Second, func() bool {
		th, err := h.c.Thread(context.Background(), h.main)
		if err != nil {
			return false
		}
		for _, m := range th.Messages {
			if m.Role() != "user" {
				continue
			}
			text, file := false, false
			for _, pt := range m.Message.Parts {
				text = text || pt.Type == "text" && pt.Text == "Describe this picture again"
				file = file || pt.Type == "file" && pt.MediaType == "image/png"
			}
			if text && file {
				return true
			}
		}
		return false
	})
	h.until("idle", 20*time.Second, func() bool { return !h.a.generating[h.main] })
	if n := len(h.a.cmp.atts[h.main]); n != 0 {
		t.Fatalf("attachments left after the resend: %d", n)
	}
}

// TestE2EW4Regen: the retry payload carries the composer's tools / MCP /
// effort as origin builds it; a click while generating stops then retries.
func TestE2EW4Regen(t *testing.T) {
	h := n2Setup(t)
	defer h.a.Close()
	n3aInject(t, h.base, h.main, "user", n3aText("Forecast?"))
	as := n3aInject(t, h.base, h.main, "assistant", n3aText("Old answer."))
	n3aOpen(h, "Old answer.")
	h.a.cmpInit()
	pl := h.a.w4RegenPayload(h.main)
	t.Logf("payload %v", pl)
	for _, k := range []string{"threadId", "tools", "enabledMCPServerIds", "model", "userMessage", "fromQuickChat"} {
		if _, ok := pl[k]; !ok {
			t.Fatalf("payload has no %s: %v", k, pl)
		}
	}
	if _, ok := pl["fastMode"]; ok {
		t.Fatal("payload has fastMode")
	}
	h.a.regenerate(h.main, as)
	h.until("generating", 10*time.Second, func() bool { return h.a.generating[h.main] })
	// Again while it streams: stop, then retry.
	h.a.regenerate(h.main, as)
	h.until("answer", 30*time.Second, func() bool { return h.mt.HasText("Done. The forecast says sunny all week.") })
	h.until("idle", 20*time.Second, func() bool { return !h.a.generating[h.main] })
	h.settle(500 * time.Millisecond)
	if w4HasSub(h.mt, "Couldn't regenerate") {
		t.Fatal("regenerate failed")
	}
	h.shotBoth(h.mt, "w4-regen", nil)
}
