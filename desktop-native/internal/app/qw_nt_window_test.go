package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestQwNtWindowClear: a card's window is as tall as a full stack, and
// clear everywhere but the card, in both appearances. The theme's
// background once filled all of it behind the card.
func TestQwNtWindowClear(t *testing.T) {
	chime, speak, use, bottom := qwNtChime, qwNtSpeak, hdnUseSystem, qwNtAtBottom
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false } // the card window, not Linux's system daemon
	qwNtAtBottom = false                        // the top-right stack's tall window
	qwNt = qwNtManager{}
	t.Cleanup(func() {
		qwNtChime, qwNtSpeak, hdnUseSystem, qwNtAtBottom = chime, speak, use, bottom
		qwNt = qwNtManager{}
	})
	a := New()
	a.qwNtNotify(qwNtNotification{Title: "Inbox", Message: "2 new emails", CTA: "View"})
	it := qwNtTop()
	w, h := qwNtWindowSize(mygo.Rectangle{}) // no work area: the full stack
	tt := ui.NewTester(func(c *ui.Context) { a.qwNtItemView(c, it) }, w, h)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		img := tt.Image()
		b := img.Bounds()
		if _, ok := tt.Find("Inbox"); !ok {
			t.Fatalf("dark=%v: no card: %v", dark, tt.Texts())
		}
		for _, pt := range [][2]int{{b.Dx() / 2, b.Dy() * 3 / 4}, {4, b.Dy() - 4}, {b.Dx() / 2, b.Dy() / 2}} {
			if _, _, _, al := img.At(pt[0], pt[1]).RGBA(); al != 0 {
				t.Errorf("dark=%v: window not clear at %v below the card (alpha %d)", dark, pt, al>>8)
			}
		}
	}
}

// TestQwNtBottomCard: where notifications show at the bottom right
// (Windows), the window is one card tall and the card's bottom sits
// qwNtPadTop above the window's, whatever the card's height.
func TestQwNtBottomCard(t *testing.T) {
	chime, speak, use, bottom := qwNtChime, qwNtSpeak, hdnUseSystem, qwNtAtBottom
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false }
	qwNtAtBottom = true
	qwNt = qwNtManager{}
	t.Cleanup(func() {
		qwNtChime, qwNtSpeak, hdnUseSystem, qwNtAtBottom = chime, speak, use, bottom
		qwNt = qwNtManager{}
	})
	a := New()
	a.qwNtNotify(qwNtNotification{Title: "Inbox", Message: "2 new emails"})
	it := qwNtTop()
	w, h := qwNtWindowSize(mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040})
	if want := int(qwNtPadTop*2 + qwNtCardMaxH); h != want {
		t.Fatalf("window height %d, want %d", h, want)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.qwNtItemView(c, it) }, w, h)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	img := tt.Image()
	// The lowest opaque row in the card's column.
	x, low := w/2, -1
	for y := 0; y < h; y++ {
		if _, _, _, al := img.At(x, y).RGBA(); al > 0x8000 {
			low = y
		}
	}
	if low < 0 {
		t.Fatal("no card drawn")
	}
	if gap := h - 1 - low; gap < int(qwNtPadTop)-4 || gap > int(qwNtPadTop)+4 {
		t.Errorf("card bottom %dpx above the window's, want about %v (card height %v)", gap, qwNtPadTop, it.cardH)
	}
}
