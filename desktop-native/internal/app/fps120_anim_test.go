package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestFps120AnimFrames runs the hand-rolled animations on a 120 Hz
// display and counts the frames each phase builds: the moving phases at
// the display's rate, the still ones (a delay, a hold) with no frames but
// the one that ends them, and none at all once the animation is over.
func TestFps120AnimFrames(t *testing.T) {
	p := theme.Light()
	type phase struct {
		name   string
		until  time.Duration // from the start
		moving bool
	}
	cases := []struct {
		name   string
		start  func(now time.Time)
		view   func(c *ui.Context)
		phases []phase
	}{
		{
			name: "hero pop (a1Pop, 220ms delay)",
			view: func(c *ui.Context) {
				a1Pop(c, ui.Box(c.Key("pop")).Size(80, 80), 220*time.Millisecond)
			},
			phases: []phase{{"delay", 220 * time.Millisecond, false}, {"pop", 640 * time.Millisecond, true}, {"after", 2640 * time.Millisecond, false}},
		},
		{
			name:  "settings anchor (a2Mark)",
			start: func(now time.Time) { a2Anc.id, a2Anc.start, a2Anc.reveal = "fps-anc", now, false },
			view: func(c *ui.Context) {
				a2Mark(c, p, "fps-anc", ui.Box(c.Key("anc")).Size(200, 40))
			},
			phases: []phase{{"pulse", a2PulseFor, true}, {"hold", a2AncFor, false}, {"after", a2AncFor + 2*time.Second, false}},
		},
		{
			name: "search line flash (ux18Flash)",
			view: func() func(c *ui.Context) {
				st := &artFilesState{}
				started := false
				return func(c *ui.Context) {
					if !started {
						started = true
						st.flashLine, st.flashAt = 1, c.Now()
					}
					ui.Box(c.Key("flash-wrap")).Size(400, 200).Children(func() { ux18Flash(c, p, st, 0) })
				}
			}(),
			phases: []phase{{"hold", 600 * time.Millisecond, false}, {"fade", 1500 * time.Millisecond, true}, {"after", 3500 * time.Millisecond, false}},
		},
	}
	// Endless ones: an ambient loop, on the window's 30 fps loop grid.
	pal := gwmPermPal(false)
	for _, lc := range []struct {
		name string
		view func(c *ui.Context)
	}{
		{"permission bob (gwmPermSR)", func(c *ui.Context) { gwmPermSR(c, pal, false, c.Now()) }},
		{"speaking avatar (botAvatarMotion)", func(c *ui.Context) { botAvatarMotion(c, "seed", 32, true) }},
	} {
		var builds int
		tt := ui.NewTester(func(c *ui.Context) { builds++; lc.view(c) }, 600, 400)
		tt.SetRefreshRate(120)
		n := builds
		tt.Advance(2 * time.Second)
		fps := float64(builds-n) / 2
		t.Logf("FPSANIM %-32s %-6s %5dms frames=%4d (%.0f/s)", lc.name, "loop", 2000, builds-n, fps)
		if fps > 32 {
			t.Errorf("%s: an endless loop at %.0f frames/s, not the 30 of the loop grid", lc.name, fps)
		}
	}
	for _, tc := range cases {
		var builds int
		on := false
		tt := ui.NewTester(func(c *ui.Context) {
			if !on {
				return
			}
			builds++
			tc.view(c)
		}, 600, 400)
		tt.SetRefreshRate(120)
		t0 := tt.Now()
		if tc.start != nil {
			tc.start(t0.Add(time.Second / 120)) // the first frame's time
		}
		on = true
		tt.Invalidate()
		var from time.Duration
		for _, ph := range tc.phases {
			n := builds
			tt.Advance(t0.Add(ph.until).Sub(tt.Now()))
			got := builds - n
			span := ph.until - from
			fps := float64(got) / span.Seconds()
			t.Logf("FPSANIM %-32s %-6s %5dms frames=%4d (%.0f/s)", tc.name, ph.name, span.Milliseconds(), got, fps)
			if ph.moving && fps < 110 {
				t.Errorf("%s: %s moved at %.0f frames/s on a 120 Hz display", tc.name, ph.name, fps)
			}
			// The frame that ends it may land a refresh past the boundary,
			// and draws the end state: two at most.
			if ph.name == "after" && got > 2 {
				t.Errorf("%s: %d frames after it ended", tc.name, got)
			}
			from = ph.until
		}
		if tt.FramePending() {
			t.Errorf("%s: still asks for frames when done", tc.name)
		}
	}
}
