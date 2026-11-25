//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2EHdcMuteAlign: the muted bells stand in one column, whatever each
// row shows after them — the spinner of a working agent, the time of an
// idle one ("2m", "8h" and "Nov 15" are all different widths).
func TestE2EHdcMuteAlign(t *testing.T) {
	old := hdcFakeMutes
	hdcFakeMutes = `{"workspaces":[],"tabs":["t1","t2"]}`
	t.Cleanup(func() { hdcFakeMutes = old })
	for _, dark := range []bool{false, true} {
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.until(t, "muted bells", func() bool { return len(tt.FindAll("Muted")) >= 2 })
		tt.Move(640, 5)
		e.idle(600 * time.Millisecond)
		shot(t, tt, "mute-align-"+map[bool]string{false: "light", true: "dark"}[dark])
		var xs []float32
		for _, r := range tt.FindAll("Muted") {
			if r.X < 266 && r.W <= 16 {
				xs = append(xs, r.X+r.W)
			}
		}
		if len(xs) < 2 {
			t.Fatalf("want 2 bells in the sidebar, got %v", xs)
		}
		for _, x := range xs[1:] {
			if d := x - xs[0]; d > .5 || d < -.5 {
				t.Errorf("bells' right edges at %v: not one column", xs)
			}
		}
		e.a.Close()
	}
}
