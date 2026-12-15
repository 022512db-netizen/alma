package app

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ux34SplitSeed is a thread t1 with a side chat "side" open beside it, as
// /side leaves them: the side chat copies t1's history and adds its own
// question and answer.
func ux34SplitSeed(t *testing.T) (*App, *ui.Tester, func(int)) {
	t.Helper()
	oldPath := cvLocalPath
	local := filepath.Join(t.TempDir(), "local.json")
	cvLocalPath = func() string { return local }
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()
	ux34Sides = map[string]*ux34Side{"side": {Parent: "t1", Base: 2}}
	t.Cleanup(func() {
		cvLocalPath = oldPath
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = false, nil
		cvLocal.mu.Unlock()
		ux34Sides = nil
		clear(ux34Quote)
		clear(ux34Prompt)
	})

	a, _ := liveApp()
	a.post = func(func()) {} // nothing async lands in these tests
	a.handleEvent(ev("message_added", mustMsg("u1", "user", "Why is wrangler secret list slow?", 0)))
	a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "It pages through every secret over the API.", 1)))
	side := api.Thread{ID: "side", Title: "Side chat · Hello", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	a.threads = append(a.threads, side)
	var msgs []api.Message
	for _, m := range []api.Message{
		mustMsg("s-u1", "user", "Why is wrangler secret list slow?", 0),
		mustMsg("s-a1", "assistant", "It pages through every secret over the API.", 1),
		mustMsg("s-u2", "user", "Can I cache the list?", 2),
		mustMsg("s-a2", "assistant", "Yes, keep it in a local file for an hour.", 3),
	} {
		m.ThreadID = "side"
		msgs = append(msgs, m)
	}
	a.state("side").data = &api.ThreadWithMessages{Thread: side, Messages: msgs}
	a.cvSplitDrop("t1", "side", "right")

	tt := ui.NewTester(a.View, 1400, 820)
	frames := func(n int) {
		for range n {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	return a, tt, frames
}

// ux34Ink reports whether r (DIPs) has drawn ink in the frame: glyphs
// make it far from uniform, a pane at opacity 0 leaves it flat.
func ux34Ink(img *image.RGBA, r ui.Rect, winW int) bool {
	s := float32(img.Rect.Dx()) / float32(winW)
	x0, y0 := int(r.X*s), int(r.Y*s)
	x1, y1 := int((r.X+r.W)*s), int((r.Y+r.H)*s)
	lo, hi := 255*3, 0
	for y := max(y0, 0); y < min(y1, img.Rect.Dy()); y++ {
		for x := max(x0, 0); x < min(x1, img.Rect.Dx()); x++ {
			o := img.PixOffset(x, y)
			v := int(img.Pix[o]) + int(img.Pix[o+1]) + int(img.Pix[o+2])
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	return hi-lo > 120
}

// Opening a side chat split the conversation, and both panes stayed
// blank (Discord: Lifesign): each pane's message list faded in from the
// frame "its" thread drew last, a slot the two panes took turns in, so
// every frame restarted both fades at opacity 0.
func TestUx34SplitPanesShowTheirMessages(t *testing.T) {
	a, tt, frames := ux34SplitSeed(t)
	frames(20) // well past the 120ms fade
	if !a.cvSplitPaneOpen("side") || a.current != "t1" {
		t.Fatalf("split not open: current %q", a.current)
	}
	img := tt.Image()
	shared := tt.FindAll("It pages through every secret over the API.")
	if len(shared) != 1 {
		t.Fatalf("the copied answer shows %d times, want 1 (main pane only, hidden in side chat): %q", len(shared), tt.Texts())
	}
	if !ux34Ink(img, shared[0], 1400) {
		t.Errorf("main pane draws the copied answer blank at %+v", shared[0])
	}
	r, ok := tt.Find("Yes, keep it in a local file for an hour.")
	if !ok {
		t.Fatalf("the side chat's answer is not in the frame: %q", tt.Texts())
	}
	if !ux34Ink(img, r, 1400) {
		t.Errorf("the side chat's answer is drawn blank at %+v", r)
	}
	if a.mp.panes["t1"] == nil || a.mp.panes["side"] == nil {
		t.Fatalf("pane fades: %v", a.mp.panes)
	}
	// Still a fade for a thread that comes in: back from the new-chat
	// page, the side chat opened alone.
	a.cvSplitClose("side")
	a.openThread("")
	frames(2)
	a.openThread("side")
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if f := a.mp.panes["side"]; f == nil || f.at != tt.Now() {
		t.Errorf("a thread opened again did not fade in: %+v", f)
	}
}

// Ask in side chat on a selection opens the right-dock Side chat tab and
// attaches the selection as a structured quote chip above its composer rather
// than pasting raw Markdown "> " lines into the draft textarea.
func TestUx34AskSelectionQuotesInSideComposer(t *testing.T) {
	a, tt, frames := ux34SplitSeed(t)
	a.ux34SetActiveSide("t1", "side")
	frames(3)
	a.ux34AskSelection("t1", "  every secret\nover the API  ")
	frames(8)
	s := a.artS()
	if !s.open || s.tab != artTabSideChat {
		t.Fatalf("dock state: open=%v tab=%q, want open on %q", s.open, s.tab, artTabSideChat)
	}
	if got := a.draft["side"]; got != "" {
		t.Fatalf("side composer draft should stay empty when quoting via chip, got %q", got)
	}
	if a.draft["t1"] != "" {
		t.Fatalf("the main thread's composer took the quote: %q", a.draft["t1"])
	}
	rt := a.n3aS().pending["side"]
	if rt == nil || len(rt.allCites()) != 1 || rt.allCites()[0].Text != "every secret\nover the API" {
		t.Fatalf("pending side cite = %+v", rt)
	}
	if !tt.HasText("1 selected snippet") {
		t.Fatalf("expected quote chip label in side chat dock: %q", tt.Texts())
	}
	if got := ux34QuoteText("a \nb"); got != "> a\n> b\n\n" {
		t.Fatalf("quote %q", got)
	}
}
