package app

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// glGroupKey keys the in-flight fade of glGroupScene.
type glGroupKey struct{}

// glGroupScene is a white window with a large red panel (far over the old
// 24000 DIP² limit of group opacity) holding a blue square: fading the
// panel as a group, the square shows blue over white (R == G); faded op
// by op, the red under it shows through (R > G).
func glGroupScene(top, height float32, moving, scaled bool) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Box(c).Width(1000).Height(800).Background(ui.RGB(255, 255, 255)).Children(func() {
			panel := ui.Box(c.Key("gl-panel")).Absolute().Left(100).Top(top).Width(800).Height(height).Background(ui.RGB(255, 0, 0))
			switch {
			case moving:
				panel.Opacity(0.2 + 0.6*panel.Loop(glGroupKey{}, time.Second, ui.Linear))
			default:
				panel.Opacity(0.5)
			}
			if scaled {
				panel.Scale(0.9, 0.9)
			}
			panel.Children(func() {
				ui.Box(c).Absolute().Left(100).Top(-top + 200).Width(300).Height(300).Background(ui.RGB(0, 0, 255))
			})
		})
	}
}

// glGroupCheck reports where, at (x, y), red shows through the blue.
func glGroupCheck(t *testing.T, tt *ui.Tester, name string, x, y int) {
	t.Helper()
	img := tt.Image()
	px := img.RGBAAt(x, y)
	if px.B < 200 || px.R > px.G+6 || px.G > px.R+6 {
		t.Errorf("%s: pixel at (%d,%d) = %v: red shows through the blue (faded op by op, not as a group)", name, x, y, px)
	}
}

// TestGLGroupOpacity checks group opacity on the software renderer for a
// large panel: settled, in motion, scrolled mostly out of the window (the
// layer holds what shows), and transformed.
func TestGLGroupOpacity(t *testing.T) {
	cases := []struct {
		name          string
		top, height   float32
		moving, scale bool
	}{
		{"settled", 100, 600, false, false},
		{"moving", 100, 600, true, false},
		{"clipped", -3000, 4200, false, false},
		{"scaled-moving", 100, 600, true, true},
	}
	for _, tc := range cases {
		tt := ui.NewTester(glGroupScene(tc.top, tc.height, tc.moving, tc.scale), 1000, 800)
		tt.Frame()
		glGroupCheck(t, tt, tc.name, 300, 350)
		if tc.moving {
			for i := 0; i < 5; i++ {
				tt.Advance(time.Second / 7)
				glGroupCheck(t, tt, fmt.Sprintf("%s frame %d", tc.name, i), 300, 350)
			}
		}
	}
}

// TestGLGroupPerf fades a 120-message thread as a whole, the way a page
// transition does, for 240 frames at 120 Hz, and reports what a frame
// costs on the CPU (build, layout, paint, and the software raster of the
// Tester) and how many allocations it makes. MYGO_PERF=1 runs it (on mac1).
func TestGLGroupPerf(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	a, _ := liveApp()
	for i := 0; i < 60; i++ {
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("u%d", i), "user", fmt.Sprintf("Question number %d about something?", i), 2*i)))
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("a%d", i), "assistant", richReply, 2*i+1)))
	}
	for _, still := range []bool{true, false} {
		name := "fade"
		if still {
			name = "still"
		}
		tt := ui.NewTester(func(c *ui.Context) {
			root := ui.Column(c.Key("gl-fade")).Width(1440).Height(900)
			if !still {
				root.Opacity(0.3 + 0.6*root.Loop(glGroupKey{}, 2*time.Second, ui.Linear))
			}
			root.Children(func() { a.View(c) })
		}, 1440, 900)
		tt.SetScale(2)
		tt.Frame()
		tt.Advance(time.Second)
		const frame = time.Second / 120
		var costs []time.Duration
		var ms0, ms1 runtime.MemStats
		runtime.ReadMemStats(&ms0)
		for i := 0; i < 240; i++ {
			start := time.Now()
			tt.Advance(frame)
			costs = append(costs, time.Since(start))
		}
		runtime.ReadMemStats(&ms1)
		t.Logf("%s: allocs/frame=%d bytes/frame=%d", name, (ms1.Mallocs-ms0.Mallocs)/240, (ms1.TotalAlloc-ms0.TotalAlloc)/240)
		glGroupReport(t, name, costs)
	}
}

// glGroupReport logs percentiles without failing: the software raster of
// a 2880×1800 frame is over budget either way.
func glGroupReport(t *testing.T, name string, costs []time.Duration) {
	t.Helper()
	s := append([]time.Duration(nil), costs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	pct := func(p float64) time.Duration { return s[int(float64(len(s)-1)*p)] }
	t.Logf("%s: frames=%d p50=%v p95=%v p99=%v", name, len(s), pct(.5), pct(.95), pct(.99))
}
