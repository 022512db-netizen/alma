package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestSpinnerStillUnderReducedMotion: a loading spinner turns, and
// stands still, asking for no frames, when the system reduces motion
// (after T3Code #33795).
func TestSpinnerStillUnderReducedMotion(t *testing.T) {
	p := theme.Light()
	var deg float32
	view := func(c *ui.Context) {
		b := ui.Box(c).Size(20, 20)
		deg = spinDeg(b, "spin", time.Second)
		b.Children(func() { g5Spinner(c, 13, p.Foreground); pjSpinner(c, 11, p.Foreground) })
	}
	tt := ui.NewTester(view, 40, 40)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if deg < 45 || !tt.FramePending() {
		t.Fatalf("spinner at %v° (pending %v), want it turning", deg, tt.FramePending())
	}
	tt2 := ui.NewTester(view, 40, 40)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	tt2.Frame()
	tt2.Advance(250 * time.Millisecond)
	if deg != 0 || tt2.FramePending() {
		t.Errorf("reduced motion: spinner at %v° (pending %v), want still", deg, tt2.FramePending())
	}
}
