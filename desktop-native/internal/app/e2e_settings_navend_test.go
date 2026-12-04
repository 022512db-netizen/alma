//go:build e2e

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESettingsNavEnd: the section list scrolled to its end leaves room
// under its last row (Usage, at the end of More, which opening Usage
// opens) rather than setting it on the window's bottom edge where the
// rounded corner cuts it (the user: "滑不到最底部，导致这里被切边").
func TestE2ESettingsNavEnd(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	const h = 560
	tt := ui.NewTester(a.SettingsView, 980, h)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	settle := func(d time.Duration) {
		for i := time.Duration(0); i < d; i += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	a.sw.tab = "usage"
	settle(600 * time.Millisecond)
	for range 20 {
		tt.Scroll(100, h/2, 0, 200)
		settle(40 * time.Millisecond)
	}
	settle(600 * time.Millisecond)
	shot(t, tt, "settings-nav-end")
	var row ui.Rect
	for _, r := range tt.FindAll("Usage") {
		if r.X < swSidebarW && r.H > 0 && r.Y > row.Y {
			row = r
		}
	}
	if row.H == 0 {
		t.Fatalf("no Usage row; texts %q", tt.Texts())
	}
	// The row is 30 tall around its text; under it, swNavEndPad.
	if end := row.Y + row.H/2 + 15; end > h-swNavEndPad+0.5 {
		t.Fatalf("Usage's row ends at %.1f, %.1f from the bottom (want %v)", end, h-end, swNavEndPad)
	}
}
