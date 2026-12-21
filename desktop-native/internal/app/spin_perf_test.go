package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestSpinCost measures what a window costs while only a loading spinner
// moves in it. SP_MODE picks the states (all by default):
//
//   - tool: a chat generating, a Bash tool running (its spinner, and the
//     generating indicator's);
//   - task: a chat generating, a Task tool running;
//   - usage: Settings on Usage, its stats loading (the server never
//     answers);
//   - about: Settings on About, an update downloading whose size is not
//     known yet (the indeterminate sweep);
//   - updater: a chat, idle, under the Software Update dialog showing
//     that download;
//   - rtk: Settings on RTK savings, its stats loading (the ring).
//
// TestSpinCostFaces (-tags e2e) measures the herdr pane with its
// subagents' card open (the bobbing faces) the same way.
//
// For each, first wall time (SP_SECS, 10s) with frames run as a window's,
// paced at 60 Hz, not drawn: builds, CPU (rusage), allocation and build
// time a second. Then 1200 frames of a 120 Hz display (10s) on the frame
// clock, each timed: how many built, and the wall time a frame took, p50
// / p99 / max, and how many went over 8.3ms. SP_BG=1 puts the window
// behind another app.
func TestSpinCost(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	secs := 10
	if n, _ := strconv.Atoi(os.Getenv("SP_SECS")); n > 0 {
		secs = n
	}
	for _, mode := range []string{"tool", "task", "usage", "about", "updater", "rtk"} {
		if m := os.Getenv("SP_MODE"); m != "" && !strings.Contains(","+m+",", ","+mode+",") {
			continue
		}
		var a *App
		var view func(c *ui.Context)
		var w, h int
		posted := make(chan func(), 1<<16)
		switch mode {
		case "tool", "task":
			var snaps map[string]*api.ThreadWithMessages
			a, snaps = tlApp(40, 4)
			a.client = api.NewClient(ciFake(t))
			a.post = func(fn func()) { posted <- fn }
			a.postQuiet = func(fn func()) { posted <- fn }
			tlOpen(a, snaps, "t0")
			depth := len(snaps["t0"].Messages)
			if mode == "tool" {
				ciGenerate(a, "t0", depth,
					map[string]any{"type": "text", "state": "done", "text": "Running the tests."},
					map[string]any{"type": "tool-Bash", "toolCallId": "sp-bash", "state": "input-available",
						"input": map[string]any{"command": "go test ./...", "description": "Run the tests"}})
			} else {
				ciGenerate(a, "t0", depth,
					map[string]any{"type": "text", "state": "done", "text": "I will ask a subagent to explore."},
					map[string]any{"type": "tool-Task", "toolCallId": "sp-task", "state": "input-available",
						"input": map[string]any{"description": "Explore the module", "prompt": "look around", "subagent_type": "Explore"}})
			}
			view, w, h = a.View, 1440, 900
		case "updater":
			var snaps map[string]*api.ThreadWithMessages
			a, snaps = tlApp(40, 4)
			a.client = api.NewClient(ciFake(t))
			a.post = func(fn func()) { posted <- fn }
			a.postQuiet = func(fn func()) { posted <- fn }
			tlOpen(a, snaps, "t0")
			prev := aboutUpd
			t.Cleanup(func() { aboutUpd = prev })
			aboutUpd = aboutUpdate{status: "downloading", version: "9.9.9", downloading: true, pending: &pkgUpdate{Version: "9.9.9"}}
			a.cvOpenUpdater()
			view, w, h = a.View, 1440, 900
		case "usage", "about", "rtk":
			stats := map[string]string{"usage": "/api/usage/stats", "about": "/api/never", "rtk": "/api/rtk/stats"}[mode]
			if mode == "about" {
				prev := aboutUpd
				t.Cleanup(func() { aboutUpd = prev })
				aboutUpd = aboutUpdate{status: "downloading", version: "9.9.9", downloading: true}
			}
			hang := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, stats) {
					select { // the stats never come
					case <-hang:
					case <-r.Context().Done():
					}
					return
				}
				rw.Write([]byte(`{}`))
			}))
			t.Cleanup(func() { close(hang); srv.CloseClientConnections(); srv.Close() })
			a = New()
			a.client = api.NewClient(srv.URL)
			a.post = func(fn func()) { posted <- fn }
			a.postQuiet = func(fn func()) { posted <- fn }
			a.settingsTree = map[string]any{"general": map[string]any{"theme": "light"}}
			a.showSettings(map[string]string{"usage": "usage", "about": "about", "rtk": "rtkSavings"}[mode], "")
			view, w, h = a.SettingsView, 980, 740
		}
		spMeasure(t, mode, secs, view, w, h, posted, nil)
		a.Close()
	}
}

// spMeasure is TestSpinCost's measuring of view, for mode: ready, when
// set, runs first with the tester and a drain of the posted callbacks.
func spMeasure(t *testing.T, mode string, secs int, view func(c *ui.Context), w, h int, posted chan func(), ready func(tt *ui.Tester, drain func())) {
	t.Helper()
	builds := 0
	var buildTime time.Duration
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		s := time.Now()
		view(c)
		buildTime += time.Since(s)
	}, w, h)
	tt.SetRefreshRate(60)
	tt.SetPaced(true)
	tt.SetRendering(false)
	if os.Getenv("SP_BG") != "" {
		tt.SetFocused(false)
		mode += "-bg"
	}
	tt.Frame()
	drain := func() {
		for {
			select {
			case fn := <-posted:
				fn()
				tt.Invalidate()
			default:
				return
			}
		}
	}
	run := func(d time.Duration) {
		end := time.Now().Add(d)
		tick := time.NewTicker(16 * time.Millisecond)
		defer tick.Stop()
		last := time.Now()
		for time.Now().Before(end) {
			select {
			case fn := <-posted:
				fn()
				tt.Invalidate()
			case now := <-tick.C:
				tt.Advance(now.Sub(last))
				last = now
			}
		}
	}
	if ready != nil {
		ready(tt, drain)
	}
	run(2 * time.Second)
	if os.Getenv("SP_TEXTS") != "" {
		t.Logf("%s texts: %q", mode, tt.Texts())
	}
	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	b0, bt0, c0 := builds, buildTime, hiCPU()
	w0 := time.Now()
	run(time.Duration(secs) * time.Second)
	wall := time.Since(w0)
	cpu := hiCPU() - c0
	runtime.ReadMemStats(&ms1)
	ws := wall.Seconds()
	t.Log(fmt.Sprintf("SPIN %-9s wall %.0fs: builds/s %.1f, cpu %.1f%%, alloc/s %.0f KB, build ms/s %.1f",
		mode, ws, float64(builds-b0)/ws, 100*cpu.Seconds()/ws,
		float64(ms1.TotalAlloc-ms0.TotalAlloc)/1024/ws, float64((buildTime-bt0).Microseconds())/1000/ws))

	// 120 Hz on the frame clock: each frame timed.
	tt.SetRefreshRate(120)
	tt.SetPaced(false)
	const frames = 1200
	var took []time.Duration
	b0 = builds
	runtime.ReadMemStats(&ms0)
	c0 = hiCPU()
	for range frames {
		drain()
		s := time.Now()
		tt.Advance(time.Second / 120)
		took = append(took, time.Since(s))
	}
	cpu = hiCPU() - c0
	runtime.ReadMemStats(&ms1)
	slices.Sort(took)
	over := 0
	for _, d := range took {
		if d > 8300*time.Microsecond {
			over++
		}
	}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	t.Log(fmt.Sprintf("SPIN %-9s 120Hz %d frames: built %d, frame ms p50 %.3f p99 %.3f max %.3f, over 8.3ms %d, cpu %.0fms, alloc %.0f KB",
		mode, frames, builds-b0, ms(took[frames/2]), ms(took[frames*99/100]), ms(took[frames-1]), over,
		ms(cpu), float64(ms1.TotalAlloc-ms0.TotalAlloc)/1024))
}
