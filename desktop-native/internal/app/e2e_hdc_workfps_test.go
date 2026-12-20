//go:build e2e

package app

// While the agent works, the herdr chat's working bar shows Alma's busy
// sprite, the shimmering label and the rolling stopwatch: endless
// decorations, which repaint only themselves, on the endless animations'
// grid (30 a second): the view is not built for them. A frame built for each
// step rebuilt, laid out and painted the whole window: at 120 Hz a working
// agent kept the window rebuilding 120 times a second for as long as it
// worked (X: susie3306, "Mac herdr tab 用起来有点卡"), ~33 on the loop grid,
// and typing, scrolling and switching sessions waited behind those frames.

import (
	"bytes"
	"log"
	"testing"
	"time"
)

func TestE2EHdcWorkingFrameRate(t *testing.T) {
	ph := &hdcPhases{}
	log.SetOutput(ph)
	t.Cleanup(func() { log.SetOutput(&bytes.Buffer{}) })

	m := hdcMoSetup(t)
	m.tt.SetScale(1)
	m.tt.SetRefreshRate(120)
	m.tt.SetFocused(true)
	m.p.until(t, "the fixture", 20*time.Second, m.tt, func() bool { return len(m.state().Items) > 0 })
	go func() { m.feed <- map[string]any{"type": "items", "items": hdcLongItems(0, 60)} }()
	m.p.until(t, "the session", 20*time.Second, m.tt, func() bool { return len(m.state().Items) >= 300 })

	sel := hdcTestSelect(m.a)
	working := *sel
	working.Pane.AgentStatus = "working"
	idle := *sel
	idle.Pane.AgentStatus = "idle"

	// frames is how many frames the pane built in a second of the tester's
	// clock, and the app's mean part of one (MYGO_FRAME_STATS=all).
	frames := func(what string, s *hdcSel) int {
		hdcTestSelect = func(a *App) *hdcSel { return s }
		for i := 0; i < 60; i++ { // the bar rises in, the composer settles
			m.drain()
			m.tt.Advance(16 * time.Millisecond)
			m.tt.Frame()
		}
		ph.take()
		start := time.Now()
		n, last := 0, m.shown
		for i := 0; i < 1000; i++ {
			m.drain()
			m.tt.Advance(time.Millisecond)
			if m.shown != last { // the view records each build's time
				n, last = n+1, m.shown
			}
		}
		wall := time.Since(start)
		app := ph.take()
		var sum float64
		for _, v := range app {
			sum += v
		}
		if len(app) > 0 { // MYGO_FRAME_STATS=all
			t.Logf("%s: %d frames built in a second at 120 Hz, app %.2f ms a frame (%.1f ms a second), wall %v",
				what, n, sum/float64(len(app)), sum, wall)
		} else {
			t.Logf("%s: %d frames built in a second at 120 Hz, wall %v", what, n, wall)
		}
		return n
	}
	frames("idle", &idle)
	if !m.tt.HasText("Stop") {
		n := frames("working", &working)
		if !m.tt.HasText("Stop") {
			t.Fatalf("the working bar does not show")
		}
		// What still builds is the stopwatch's text, once a second of the
		// wall clock, and the fixture's replies as they land (3..8 seen on
		// mac1, against 33 when the decorations built every frame).
		if n > 12 {
			t.Errorf("a working agent's pane built %d frames a second at 120 Hz, want the decorations to paint without building", n)
		}
		if !d1Moves(m.tt) {
			t.Error("the working bar stood still")
		}
	}
}
