package app

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr/herdrsynth"
)

// hiFake is a backend with a big herdr (herdrsynth: HI_PANES agents, 11
// working) whose titles tick every `every`, as a busy herdr-core sends an
// idle desktop; every other route answers {}.
func hiFake(t *testing.T, f herdrsynth.Feed, every time.Duration, sent, reqs *atomic.Int64) string {
	t.Helper()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		if os.Getenv("HI_REQLOG") != "" {
			t.Logf("req %s %s", r.Method, r.URL.Path)
		}
		js(w, map[string]any{})
	})
	mux.HandleFunc("/api/herdr/info", func(w http.ResponseWriter, r *http.Request) { js(w, map[string]any{"online": true}) })
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(m map[string]any) bool {
			b, _ := json.Marshal(m)
			return c.Write(ctx, websocket.MessageText, b) == nil
		}
		go func() {
			for {
				if _, _, err := c.Read(ctx); err != nil {
					return
				}
			}
		}()
		if !send(map[string]any{"type": "herdr", "online": true}) || !send(map[string]any{"type": "snapshot", "seq": 1, "snapshot": f.Snapshot()}) {
			return
		}
		tk := time.NewTicker(every)
		defer tk.Stop()
		for tick := 1; ; tick++ {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			if !send(f.Delta(tick+1, tick)) {
				return
			}
			sent.Add(1)
		}
	})
	mux.HandleFunc("/ws/", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

type hiSealer struct{}

func (hiSealer) available() bool                 { return true }
func (hiSealer) seal(t string) (string, error)   { return t, nil }
func (hiSealer) unseal(v string) (string, error) { return v, nil }

func hiCPU() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// TestHerdrIdle measures what an idle window costs while a big herdr's
// agents work: the CPU, builds and allocation per topology delta, with
// the window on a chat (home) and on Herdr's agents list (herdr), focused
// or, with HI_BG set, behind another app. Deltas come every HI_EVERY
// (100ms) for HI_SECS (10) seconds; frames run as asked, as a window's
// would.
func TestHerdrIdle(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	// No Keychain: the hosts list is a file, sealed by nothing.
	store := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hiSealer{}, now: time.Now}
	prevStore := hoStoreFn
	hoStoreFn = func() *hoStore { return store }
	t.Cleanup(func() { hoStoreFn = prevStore })
	panes, _ := strconv.Atoi(os.Getenv("HI_PANES"))
	if panes == 0 {
		panes = 480
	}
	every := 100 * time.Millisecond
	if d, err := time.ParseDuration(os.Getenv("HI_EVERY")); err == nil {
		every = d
	}
	secs := 10
	if n, _ := strconv.Atoi(os.Getenv("HI_SECS")); n > 0 {
		secs = n
	}
	for _, mode := range []string{"home", "herdr"} {
		if m := os.Getenv("HI_MODE"); m != "" && m != mode {
			continue
		}
		var sent, reqs atomic.Int64
		fake := hiFake(t, herdrsynth.Feed{Panes: panes, Spaces: 11, Working: 11}, every, &sent, &reqs)
		a, _ := tlApp(40, 0)
		if os.Getenv("HI_CLIENT") != "" { // the backend's polls go to the fake as well
			a.client = api.NewClient(fake)
		}
		type postedFn struct {
			fn     func()
			redraw bool
		}
		posted := make(chan postedFn, 1<<16)
		a.post = func(fn func()) { posted <- postedFn{fn, true} }
		a.postQuiet = func(fn func()) { posted <- postedFn{fn, false} }
		builds := 0
		var buildTime time.Duration
		tt := ui.NewTester(func(c *ui.Context) {
			builds++
			s := time.Now()
			a.View(c)
			buildTime += time.Since(s)
		}, 1440, 900)
		tt.SetRefreshRate(60)
		// Frames come one a refresh, as a window's, and are not drawn in
		// memory: a GPU draws a window's, and the CPU's drawing would
		// swamp what building and laying out cost.
		tt.SetPaced(true)
		tt.SetRendering(false)
		a.hdsConnect(fake)
		tt.Frame()
		// run pumps posted work for d, as the main thread does: what was
		// posted invalidates the window, built anew at the next of the
		// display's 60 Hz refreshes; the clock moves with the wall's.
		run := func(d time.Duration) {
			end := time.Now().Add(d)
			tick := time.NewTicker(16 * time.Millisecond)
			defer tick.Stop()
			last := time.Now()
			for time.Now().Before(end) {
				select {
				case p := <-posted:
					p.fn()
					if p.redraw {
						tt.Invalidate()
					}
				case now := <-tick.C:
					tt.Advance(now.Sub(last))
					last = now
				}
			}
		}
		live := func() bool {
			sel := a.hdsSelected()
			return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == panes
		}
		for start := time.Now(); !live(); {
			if time.Since(start) > 20*time.Second {
				t.Fatalf("%s: herdr never went live", mode)
			}
			run(50 * time.Millisecond)
		}
		if mode == "herdr" {
			if err := tt.Click("Herdr"); err != nil {
				t.Fatalf("no Herdr toggle: %v", err)
			}
		}
		bg := os.Getenv("HI_BG") != ""
		if bg { // behind another app, as a window mostly is while agents work
			tt.SetFocused(false)
		}
		run(2 * time.Second)
		if p := os.Getenv("HI_PROF"); p != "" {
			f, _ := os.Create(p + "." + mode)
			pprof.StartCPUProfile(f)
		}
		var ms0, ms1 runtime.MemStats
		runtime.ReadMemStats(&ms0)
		b0, bt0, s0, c0, r0 := builds, buildTime, sent.Load(), hiCPU(), reqs.Load()
		w0 := time.Now()
		run(time.Duration(secs) * time.Second)
		wall := time.Since(w0)
		cpu := hiCPU() - c0
		runtime.ReadMemStats(&ms1)
		if os.Getenv("HI_PROF") != "" {
			pprof.StopCPUProfile()
		}
		n := sent.Load() - s0
		if n == 0 {
			t.Fatalf("%s: no deltas", mode)
		}
		per := func(d time.Duration) time.Duration { return (d / time.Duration(n)).Round(time.Microsecond) }
		if bg {
			mode += "-bg"
		}
		t.Log(fmt.Sprintf("%-8s %d panes, %d deltas in %v: cpu/delta %v (process, all goroutines), builds/delta %.2f, build/delta %v, alloc/delta %.1f KB, cpu %.1f%%, builds/s %.1f, http req/min %.1f",
			mode, panes, n, wall.Round(time.Millisecond), per(cpu), float64(builds-b0)/float64(n), per(buildTime-bt0),
			float64(ms1.TotalAlloc-ms0.TotalAlloc)/1024/float64(n), 100*cpu.Seconds()/wall.Seconds(), float64(builds-b0)/wall.Seconds(), float64(reqs.Load()-r0)/wall.Minutes()))
		a.Close()
	}
}
