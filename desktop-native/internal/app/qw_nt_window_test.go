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
	chime, speak, use := qwNtChime, qwNtSpeak, hdnUseSystem
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false } // the card window, not Linux's system daemon
	qwNt = qwNtManager{}
	t.Cleanup(func() { qwNtChime, qwNtSpeak, hdnUseSystem = chime, speak, use; qwNt = qwNtManager{} })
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
