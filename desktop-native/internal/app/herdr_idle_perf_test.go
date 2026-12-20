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
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
func hiFake(t *testing.T, f herdrsynth.Feed, every time.Duration, sent, reqs *atomic.Int64, kinds *hiReqKinds) string {
	t.Helper()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		kinds.add(r.Method + " " + r.URL.Path)
		if os.Getenv("HI_REQLOG") != "" {
			t.Logf("req %s %s", r.Method, r.URL.Path)
		}
		js(w, map[string]any{})
	})
	// An agent's screen, as pane.read reads it: Claude Code at work.
	mux.HandleFunc("/api/herdr/rpc", func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		var body struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		key := "POST /api/herdr/rpc " + body.Method
		if body.Method == "pane.read" {
			key += " " + fmt.Sprint(body.Params["format"])
		}
		kinds.add(key)
		if os.Getenv("HI_REQLOG") != "" {
			t.Logf("req %s", key)
		}
		res := map[string]any{}
		if body.Method == "pane.read" {
			res["read"] = map[string]any{"text": "● Reading the module\n\n✻ Thinking… (12s · esc to interrupt)\n────────\n❯ \n────────\n"}
		}
		js(w, map[string]any{"result": res})
	})
	// A transcript: one reply per pane.
	mux.HandleFunc("/api/herdr/chat", func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		key := "GET /api/herdr/chat limit=" + r.URL.Query().Get("limit")
		kinds.add(key)
		if os.Getenv("HI_REQLOG") != "" {
			t.Logf("req %s %s", key, r.URL.RawQuery)
		}
		pane := r.URL.Query().Get("pane")
		js(w, map[string]any{"session_id": "s-" + pane, "page": map[string]any{"start": 0, "end": 1, "items": []any{
			map[string]any{"id": pane + "-1", "kind": "assistant", "text": "Done: the module is refactored.", "time": "2026-12-20T10:00:00Z"},
		}}})
	})
	// Every pane's last item at once (chat_last.go); HI_NOLAST=1 is a
	// server without the route.
	mux.HandleFunc("/api/herdr/chat/last", func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		kinds.add("POST /api/herdr/chat/last")
		if os.Getenv("HI_NOLAST") != "" {
			http.NotFound(w, r)
			return
		}
		var in struct{ Panes []string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		last := map[string]any{}
		for _, p := range in.Panes {
			last[p] = map[string]any{"id": p + "-1", "time": "2026-12-20T10:00:00Z"}
		}
		js(w, map[string]any{"last": last})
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

// hiReqKinds counts the backend's requests by route (and herdr RPC method).
type hiReqKinds struct {
	mu sync.Mutex
	n  map[string]int
}

func (k *hiReqKinds) add(key string) {
	k.mu.Lock()
	if k.n == nil {
		k.n = map[string]int{}
	}
	k.n[key]++
	k.mu.Unlock()
}

func (k *hiReqKinds) snapshot() map[string]int {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make(map[string]int, len(k.n))
	for key, n := range k.n {
		out[key] = n
	}
	return out
}

type hiSealer struct{}

func (hiSealer) available() bool                 { return true }
func (hiSealer) seal(t string) (string, error)   { return t, nil }
func (hiSealer) unseal(v string) (string, error) { return v, nil }

func hiCPU() time.Duration {
	cpu, _ := perfRusage()
	return cpu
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
	if os.Getenv("HI_MEMPROF") != "" {
		runtime.MemProfileRate = 4096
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
	// agent: Herdr with one working Claude's conversation open (HI_OPEN,
	// p0), as the window mostly is while someone follows an agent.
	for _, mode := range []string{"home", "herdr", "agent"} {
		if m := os.Getenv("HI_MODE"); m != "" && m != mode {
			continue
		}
		var sent, reqs atomic.Int64
		var kinds hiReqKinds
		fake := hiFake(t, herdrsynth.Feed{Panes: panes, Spaces: 11, Working: 11}, every, &sent, &reqs, &kinds)
		a, _ := tlApp(40, 0)
		if os.Getenv("HI_CLIENT") != "" { // the backend's polls go to the fake as well
			a.client = api.NewClient(fake)
		}
		type postedFn struct {
			fn     func()
			redraw bool
		}
		posted := make(chan postedFn, 1<<16)
		var postBy hiReqKinds // HI_POSTTRACE: who posts redrawing work
		var postAt map[string]int
		postTrace := os.Getenv("HI_POSTTRACE") != ""
		a.post = func(fn func()) {
			if postTrace {
				postBy.add(hiCaller())
			}
			posted <- postedFn{fn, true}
		}
		a.postQuiet = func(fn func()) { posted <- postedFn{fn, false} }
		if postTrace {
			// Posts in the measured span only (postAt: its start's counts).
			defer func() {
				for k, n := range postBy.snapshot() {
					if n -= postAt[k]; n > 0 {
						t.Logf("%-8s posts %6d  %s", mode, n, k)
					}
				}
			}()
		}
		builds := 0
		// HI_POSTTRACE: builds that follow posted work, and the rest (an
		// After, an animation frame the view asked for).
		invPending, postedBuilds := false, 0
		var buildTime time.Duration
		tt := ui.NewTester(func(c *ui.Context) {
			builds++
			if invPending {
				invPending, postedBuilds = false, postedBuilds+1
			}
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
						invPending = true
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
		if mode == "herdr" || mode == "agent" {
			if err := tt.Click("Herdr"); err != nil {
				t.Fatalf("no Herdr toggle: %v", err)
			}
		}
		if mode == "agent" {
			open := os.Getenv("HI_OPEN")
			if open == "" {
				open = "p0"
			}
			a.hdsOpenPane(a.hdsSelected().Host.ID, open)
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
		// HI_MEMPROF: heap profiles at the span's start and end (diff them
		// with pprof -base for what the span allocated).
		memProf := func(suffix string) {
			if p := os.Getenv("HI_MEMPROF"); p != "" {
				runtime.GC()
				f, _ := os.Create(p + "." + mode + "." + suffix)
				pprof.Lookup("allocs").WriteTo(f, 0)
				f.Close()
			}
		}
		memProf("0")
		var ms0, ms1 runtime.MemStats
		runtime.ReadMemStats(&ms0)
		b0, bt0, s0, c0, r0, k0 := builds, buildTime, sent.Load(), hiCPU(), reqs.Load(), kinds.snapshot()
		postAt = postBy.snapshot()
		pb0 := postedBuilds
		w0 := time.Now()
		run(time.Duration(secs) * time.Second)
		wall := time.Since(w0)
		cpu := hiCPU() - c0
		runtime.ReadMemStats(&ms1)
		if os.Getenv("HI_PROF") != "" {
			pprof.StopCPUProfile()
		}
		memProf("1")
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
		if postTrace {
			t.Logf("%-8s builds after posted work %d, others %d", mode, postedBuilds-pb0, builds-b0-(postedBuilds-pb0))
		}
		if os.Getenv("HI_CLIENT") != "" { // where the requests went, a minute
			k1 := kinds.snapshot()
			keys := make([]string, 0, len(k1))
			for key := range k1 {
				if k1[key] > k0[key] {
					keys = append(keys, key)
				}
			}
			sort.Slice(keys, func(i, j int) bool { return k1[keys[i]]-k0[keys[i]] > k1[keys[j]]-k0[keys[j]] })
			for _, key := range keys {
				t.Logf("%-8s req/min %6.1f  %s", mode, float64(k1[key]-k0[key])/wall.Minutes(), key)
			}
			// What connecting cost, before the measured span.
			t.Logf("%-8s connect: %d GET /api/herdr/chat limit=1, %d POST /api/herdr/chat/last, %d requests in all", mode, k0["GET /api/herdr/chat limit=1"], k0["POST /api/herdr/chat/last"], r0)
		}
		a.Close()
	}
}

// hiCaller is the first caller outside the update helpers.
func hiCaller() string {
	pcs := make([]uintptr, 16)
	n := runtime.Callers(3, pcs)
	fr := runtime.CallersFrames(pcs[:n])
	for {
		f, more := fr.Next()
		fn := f.Function
		if !strings.Contains(fn, "App).update") && !strings.Contains(fn, "App).onUI") && !strings.Contains(fn, "App).updateIf") {
			return fmt.Sprintf("%s:%d", fn, f.Line)
		}
		if !more {
			return "?"
		}
	}
}
