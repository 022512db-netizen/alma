//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// vbE2EDesktop draws a desktop-like fill under a clear window's view, so
// the shots show where the material would frost.
func vbE2EDesktop(view func(c *ui.Context)) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#6d8fb3")).Children(func() { view(c) })
	}
}

// TestE2EVbNtMaterial: on macOS the toast card has no fill of its own, the
// Popover material under it is its background (alma-notifications
// addon.mm); without the material it keeps bg-card/82.
func TestE2EVbNtMaterial(t *testing.T) {
	qwNtE2EReset(t)
	a := New()
	tt := ui.NewTester(vbE2EDesktop(a.qwNtPanelView), qwNtPanelW, qwNtPanelH)
	tt.SetScale(2)
	for _, scheme := range []string{"light", "dark"} {
		for _, mat := range []bool{false, true} {
			qwNt = qwNtManager{}
			tt.SetDark(scheme == "dark")
			tt.SetVibrancy(mat)
			tt.Move(2, 300)
			a.qwNtNotify(qwNtNotification{Title: "Inbox", Message: "2 new emails, latest from Ada"})
			tt.Frame()
			tt.Advance(700 * time.Millisecond)
			name := scheme + "-vb-nt-fill"
			if mat {
				name = scheme + "-vb-nt-material"
			}
			shot(t, tt, name)
			if !tt.HasText("Inbox") {
				t.Fatalf("card missing: %v", tt.Texts())
			}
		}
	}
}

// TestE2EVbPip: the PiP panel is clear where the HUD material shows
// (pipStack.ts vibrancy 'hud'), #1c1c1e without it.
func TestE2EVbPip(t *testing.T) {
	a := New()
	tt := ui.NewTester(vbE2EDesktop(a.bpPipView), bpPipW, bpPipH)
	tt.SetScale(2)
	for _, mat := range []bool{false, true} {
		tt.SetVibrancy(mat)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		name := "vb-pip-opaque"
		if mat {
			name = "vb-pip-material"
		}
		shot(t, tt, name)
	}
}
