package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestComposerCopy: text selected in the composer copies, by the Edit
// menu's Copy (how Command+C reaches it on macOS) and by the key itself,
// also after text in a reply was selected first (Discord: Sloan, "在聊天框
// 里现在没法复制文字").
func TestComposerCopy(t *testing.T) {
	for _, way := range []string{"menu", "key", "menu-after-reply-selection", "key-after-reply-selection"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer worth quoting here", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		caret, ok := tt.TextCaret()
		if !ok {
			t.Fatalf("%s: the composer has no caret", way)
		}
		if strings.HasSuffix(way, "-after-reply-selection") {
			r, ok := tt.Find("An answer worth quoting here")
			if !ok {
				t.Fatalf("%s: no answer on screen: %v", way, tt.Texts())
			}
			y := r.Y + r.H/2
			tt.Press(r.X+2, y)
			tt.Move(r.X+r.W/2, y)
			tt.Release(r.X+r.W/2, y)
			tt.Frame()
			tt.ClickAt(caret.X+1, caret.Y+caret.H/2)
			tt.Frame()
		}
		tt.Type("hello copy")
		tt.Frame()
		if got := a.draft[a.current]; got != "hello copy" {
			t.Fatalf("%s: typed draft %q", way, got)
		}
		tt.SetClipboard("before")
		if strings.HasPrefix(way, "menu") {
			tt.Command("selectAll")
			tt.Frame()
			for _, cmd := range []string{"copy", "cut", "paste"} {
				if !tt.CommandEnabled(cmd) {
					t.Errorf("%s: Edit › %s is off with the draft selected", way, cmd)
				}
			}
			tt.Command("copy")
		} else {
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyC)
		}
		tt.Frame()
		tt.Frame()
		if got := tt.Clipboard(); got != "hello copy" {
			t.Errorf("%s: copied %q, want %q", way, got, "hello copy")
		}
	}
}

// TestComposerCopyPasteWhileGenerating: Sloan's composer was empty with a
// reply still streaming; copy and paste work there too.
func TestComposerCopyPasteWhileGenerating(t *testing.T) {
	for _, way := range []string{"menu", "key"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "", 1)))
		a.handleEvent(ev("message_delta", map[string]any{"messageId": "a1", "threadId": "t1", "deltas": []map[string]any{
			{"type": "text_append", "seq": 1, "partIndex": 0, "text": "Streaming along"},
		}}))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		tt.SetClipboard("pasted words")
		if !tt.CommandEnabled("paste") {
			t.Errorf("%s: Edit › paste is off while generating", way)
		}
		if way == "menu" {
			tt.Command("paste")
		} else {
			tt.Key(ui.Cmd, ui.KeyV)
		}
		tt.Frame()
		if got := a.draft[a.current]; got != "pasted words" {
			t.Errorf("%s: paste while generating left draft %q", way, got)
		}
		tt.Type(" more")
		tt.Frame()
		tt.SetClipboard("before")
		if way == "menu" {
			tt.Command("selectAll")
			tt.Frame()
			for _, cmd := range []string{"copy", "cut", "paste"} {
				if !tt.CommandEnabled(cmd) {
					t.Errorf("%s: Edit › %s is off while generating", way, cmd)
				}
			}
			tt.Command("copy")
		} else {
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyC)
		}
		tt.Frame()
		if got, want := tt.Clipboard(), a.draft[a.current]; got != want || got == "" {
			t.Errorf("%s: copy while generating gave %q, draft %q", way, got, want)
		}
	}
}

// TestReplySelectionCopy: text dragged over in a reply copies by Command+C
// and by Edit › Copy, with a reply still streaming and without, and with
// the composer holding the keyboard (Discord: Sloan).
func TestReplySelectionCopy(t *testing.T) {
	for _, generating := range []bool{false, true} {
		for _, way := range []string{"menu", "key"} {
			name := fmt.Sprintf("%s generating=%v", way, generating)
			a, _ := liveApp()
			a.defaultModel = "p:m"
			if generating {
				a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
			}
			a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
			a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer worth quoting here", 1)))
			tt := ui.NewTester(a.View, 1200, 800)
			for range 3 {
				tt.Frame()
			}
			r, ok := tt.Find("An answer worth quoting here")
			if !ok {
				r, ok = tt.Find("An answer") // still being revealed
			}
			if !ok {
				t.Fatalf("%s: no answer on screen: %v", name, tt.Texts())
			}
			y := r.Y + r.H/2
			tt.Press(r.X+1, y)
			tt.Move(r.X+r.W/2, y)
			tt.Move(r.X+r.W+4, y)
			tt.Release(r.X+r.W+4, y)
			tt.Frame()
			tt.SetClipboard("before")
			if way == "menu" {
				if !tt.CommandEnabled("copy") {
					t.Errorf("%s: Edit › copy is off with reply text selected", name)
				}
				tt.Command("copy")
			} else {
				tt.Key(ui.Cmd, ui.KeyC)
			}
			tt.Frame()
			if got := tt.Clipboard(); !strings.Contains(got, "An answer") {
				t.Errorf("%s: copied %q", name, got)
			}
		}
	}
}

// TestComposerDragSelectCopy: text dragged over with the mouse in the
// composer copies by Command+C, with a reply streaming and without
// (Discord: Sloan).
func TestComposerDragSelectCopy(t *testing.T) {
	for _, generating := range []bool{false, true} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		if generating {
			a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		}
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		tt.Type("dragged words here")
		tt.Frame()
		tt.Frame()
		c, ok := tt.TextCaret()
		if !ok {
			t.Fatalf("generating=%v: no caret", generating)
		}
		y := c.Y + c.H/2
		tt.Press(c.X+1, y)
		tt.Move(c.X-60, y)
		tt.Move(c.X-400, y)
		tt.Release(c.X-400, y)
		tt.Frame()
		tt.SetClipboard("before")
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, "dragged words") {
			t.Errorf("generating=%v: drag-select + Cmd+C copied %q", generating, got)
		}
		tt.SetClipboard("before")
		if !tt.CommandEnabled("copy") {
			t.Errorf("generating=%v: Edit › copy off after drag-select", generating)
		}
		tt.Command("copy")
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, "dragged words") {
			t.Errorf("generating=%v: drag-select + Edit › Copy copied %q", generating, got)
		}
	}
}

// TestComposerContextMenuCopy: a right-click on text selected in the
// composer offers Copy, and Copy copies it — with a reply streaming and
// without (Discord: Sloan).
func TestComposerContextMenuCopy(t *testing.T) {
	for _, generating := range []bool{false, true} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		if generating {
			a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		}
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		tt.Type("menu copied words")
		tt.Frame()
		c, _ := tt.TextCaret()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Frame()
		tt.RightClickAt(c.X-30, c.Y+c.H/2)
		tt.Frame()
		menu := tt.Menu()
		t.Logf("generating=%v: menu %v", generating, menu)
		tt.SetClipboard("before")
		if err := tt.ChooseMenuItem("Copy"); err != nil {
			t.Errorf("generating=%v: no Copy in %v: %v", generating, menu, err)
			continue
		}
		tt.Frame()
		if got := tt.Clipboard(); got != "menu copied words" {
			t.Errorf("generating=%v: context Copy copied %q", generating, got)
		}
	}
}

// TestUserBubbleSelectionCopy: text dragged over in a user's own message
// copies by Command+C (Discord: Sloan).
func TestUserBubbleSelectionCopy(t *testing.T) {
	for _, generating := range []bool{false, true} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		if generating {
			a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		}
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		r, ok := tt.Find("please copy my question")
		if !ok {
			t.Fatalf("generating=%v: no user message: %v", generating, tt.Texts())
		}
		y := r.Y + r.H/2
		tt.Press(r.X+1, y)
		tt.Move(r.X+r.W/2, y)
		tt.Move(r.X+r.W-1, y)
		tt.Release(r.X+r.W-1, y)
		tt.Frame()
		tt.SetClipboard("before")
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, "copy my") {
			t.Errorf("generating=%v: user bubble drag + Cmd+C copied %q", generating, got)
		}
	}
}

// TestSelectionSurvivesStreaming: a selection made while a reply streams
// is still there to copy after more of the reply arrives — in the composer
// and in the messages (Discord: Sloan).
func TestSelectionSurvivesStreaming(t *testing.T) {
	for _, where := range []string{"composer", "user-bubble", "reply"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "", 1)))
		seq := 0
		delta := func(text string) {
			seq++
			a.handleEvent(ev("message_delta", map[string]any{"messageId": "a1", "threadId": "t1", "deltas": []map[string]any{
				{"type": "text_append", "seq": seq, "partIndex": 0, "text": text},
			}}))
		}
		delta("Streaming along nicely")
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		want := ""
		switch where {
		case "composer":
			tt.Type("draft to copy")
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyA)
			want = "draft to copy"
		case "user-bubble", "reply":
			text := "please copy my question"
			if where == "reply" {
				text = "Streaming"
			}
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("%s: %q not on screen: %v", where, text, tt.Texts())
			}
			y := r.Y + r.H/2
			tt.Press(r.X+1, y)
			tt.Move(r.X+r.W/2, y)
			tt.Move(r.X+r.W-1, y)
			tt.Release(r.X+r.W-1, y)
			want = text[:6]
		}
		tt.Frame()
		for i := range 5 {
			delta(fmt.Sprintf(" more %d", i))
			tt.Frame()
		}
		tt.SetClipboard("before")
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, want) {
			t.Errorf("%s: after more of the reply streamed, Cmd+C copied %q", where, got)
		}
	}
}

// TestComposerCopyAfterIMEAndRefocus: Chinese typed through an input method,
// and the window left for another app and come back to, still copy from the
// composer by the Edit menu (Discord: Sloan).
func TestComposerCopyAfterIMEAndRefocus(t *testing.T) {
	for _, way := range []string{"ime", "refocus", "ime+refocus"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "a question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		want := "plain words"
		if strings.Contains(way, "ime") {
			tt.Compose("zhong", 5)
			tt.Frame()
			tt.Compose("中文", 2)
			tt.Frame()
			tt.Type("中文")
			tt.Frame()
			want = "中文"
		} else {
			tt.Type(want)
			tt.Frame()
		}
		if strings.Contains(way, "refocus") {
			tt.SetFocused(false)
			tt.Frame()
			tt.Advance(2 * 1e9)
			tt.SetFocused(true)
			tt.Frame()
		}
		tt.SetClipboard("before")
		tt.Command("selectAll")
		tt.Frame()
		if !tt.CommandEnabled("copy") {
			t.Errorf("%s: Edit › Copy off with the draft %q selected", way, a.draft[a.current])
		}
		tt.Command("copy")
		tt.Frame()
		if got := tt.Clipboard(); got != want {
			t.Errorf("%s: copied %q, draft %q", way, got, a.draft[a.current])
		}
	}
}

// TestSelectionSurvivesLiveClock: the live turn's clock ticks each second
// and rolls its digits; a selection made in the conversation or the
// composer is still there to copy after it has ticked (Discord: Sloan).
func TestSelectionSurvivesLiveClock(t *testing.T) {
	for _, where := range []string{"composer", "user-bubble", "reply"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
		m := mustMsg("a1", "assistant", "", 1)
		m.CreatedAt = time.Now().Add(-58500 * time.Millisecond).UTC().Format(time.RFC3339Nano)
		m.Message.Parts = []api.Part{{Type: "reasoning", Text: "pondering", State: "streaming"}}
		if where == "reply" {
			m.Message.Parts = append(m.Message.Parts, api.Part{Type: "text", Text: "Streaming along nicely"})
		}
		a.handleEvent(ev("message_added", m))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		want := ""
		switch where {
		case "composer":
			tt.Type("draft to copy")
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyA)
			want = "draft to copy"
		default:
			text := "please copy my question"
			if where == "reply" {
				text = "Streaming"
			}
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("%s: %q not on screen: %v", where, text, tt.Texts())
			}
			y := r.Y + r.H/2
			tt.Press(r.X+1, y)
			tt.Move(r.X+r.W/2, y)
			tt.Move(r.X+r.W-1, y)
			tt.Release(r.X+r.W-1, y)
			want = text[:6]
		}
		tt.Frame()
		before := strings.Join(tt.Texts(), " ")
		for range 30 {
			time.Sleep(60 * time.Millisecond)
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		after := strings.Join(tt.Texts(), " ")
		t.Logf("%s: %s", where, after)
		if before == after {
			t.Logf("%s: the clock did not visibly tick: %s", where, after)
		}
		tt.SetClipboard("before")
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, want) {
			t.Errorf("%s: after the clock ticked, Cmd+C copied %q (want %q)\nbefore: %s\nafter: %s", where, got, want, before, after)
		}
	}
}

// TestMessageSelectionContextMenuCopy: text dragged over in a reply or a
// user's own message has Copy in the menu a right-click on it opens.
func TestMessageSelectionContextMenuCopy(t *testing.T) {
	for _, where := range []string{"reply", "user-bubble"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer worth copying", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		text := "An answer worth copying"
		if where == "user-bubble" {
			text = "please copy my question"
		}
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%s: %q not on screen: %v", where, text, tt.Texts())
		}
		y := r.Y + r.H/2
		tt.Press(r.X+1, y)
		tt.Move(r.X+r.W/2, y)
		tt.Move(r.X+r.W-1, y)
		tt.Release(r.X+r.W-1, y)
		tt.Frame()
		tt.RightClickAt(r.X+r.W/3, y)
		tt.Frame()
		menu := tt.Menu()
		t.Logf("%s: menu %v", where, menu)
		tt.SetClipboard("before")
		if err := tt.ChooseMenuItem("Copy"); err != nil {
			t.Errorf("%s: no Copy in %v: %v", where, menu, err)
			continue
		}
		tt.Frame()
		if got := tt.Clipboard(); !strings.Contains(got, text[:6]) {
			t.Errorf("%s: context Copy copied %q", where, got)
		}
	}
}

// TestMessageSelectionCopyEnabled: with text dragged over in a reply or a
// user's own message, the Edit menu offers Copy, as macOS asks before
// Command+C reaches the content; the composer focused before, and a reply
// being generated, change nothing.
func TestMessageSelectionCopyEnabled(t *testing.T) {
	for _, where := range []string{"reply", "user-bubble"} {
		for _, generating := range []bool{false, true} {
			for _, typed := range []bool{false, true} {
				name := fmt.Sprintf("%s generating=%v typed=%v", where, generating, typed)
				a, _ := liveApp()
				a.defaultModel = "p:m"
				if generating {
					a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
				}
				a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
				a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer", 1)))
				tt := ui.NewTester(a.View, 1200, 800)
				for range 3 {
					tt.Frame()
				}
				if typed {
					tt.Type("draft")
					tt.Frame()
				}
				text := "An answer"
				if where == "user-bubble" {
					text = "please copy my question"
				}
				r, ok := tt.Find(text)
				if !ok {
					t.Fatalf("%s: %q not on screen: %v", name, text, tt.Texts())
				}
				y := r.Y + r.H/2
				tt.Press(r.X+1, y)
				tt.Move(r.X+r.W/2, y)
				tt.Move(r.X+r.W-1, y)
				tt.Release(r.X+r.W-1, y)
				tt.Frame()
				if !tt.CommandEnabled("copy") {
					t.Errorf("%s: Copy is disabled with a selection", name)
				}
				tt.SetClipboard("before")
				tt.Command("copy")
				tt.Frame()
				if got := tt.Clipboard(); !strings.Contains(got, text[:6]) {
					t.Errorf("%s: Copy copied %q", name, got)
				}
			}
		}
	}
}

// TestMessageSelectionPillCopy: text dragged over in a reply or a user's
// own message gets the selection pill, whose first action, Copy, puts it on
// the clipboard and leaves it selected (Discord: Sloan).
func TestMessageSelectionPillCopy(t *testing.T) {
	for _, where := range []string{"reply", "user-bubble"} {
		a, _ := liveApp()
		a.defaultModel = "p:m"
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "please copy my question", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "An answer worth copying", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		text := "An answer worth copying"
		if where == "user-bubble" {
			text = "please copy my question"
		}
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%s: %q not on screen: %v", where, text, tt.Texts())
		}
		y := r.Y + r.H/2
		tt.Press(r.X+1, y)
		tt.Move(r.X+r.W/2, y)
		tt.Move(r.X+r.W-1, y)
		tt.Release(r.X+r.W-1, y)
		for range 3 {
			tt.Frame()
		}
		q, ok := tt.Find("Quote")
		if !ok {
			t.Fatalf("%s: no selection pill: %v", where, tt.Texts())
		}
		tt.SetClipboard("before")
		tt.ClickAt(q.X-14, q.Y+q.H/2) // Copy, just before Quote
		tt.Frame()
		if got := tt.Clipboard(); got != text {
			t.Errorf("%s: pill Copy copied %q, want %q", where, got, text)
		}
		if _, ok := tt.Find("Quote"); ok {
			t.Errorf("%s: the pill stayed open after Copy", where)
		}
		tt.SetClipboard("after")
		tt.Command("copy")
		tt.Frame()
		if got := tt.Clipboard(); got != text {
			t.Errorf("%s: the selection did not stay: Copy after the pill copied %q", where, got)
		}
	}
}
