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
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ciFake answers every request with a 503, as a backend busy elsewhere:
// the window's polls go somewhere, and nothing it gets back changes what
// it shows (an empty answer to the open chat's fetch would empty it).
func ciFake(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("CI_REQLOG") != "" {
			t.Logf("req %s %s", r.Method, r.URL.Path)
		}
		// CI_STATUS answers with another status: 404, as a backend without
		// the routes asked for, leaves out the 503's retries. A thread's own
		// routes stay busy: a 404 there removes the open chat.
		code := http.StatusServiceUnavailable
		if n, _ := strconv.Atoi(os.Getenv("CI_STATUS")); n > 0 && !strings.HasPrefix(r.URL.Path, "/api/threads/") {
			code = n
		}
		http.Error(w, "busy", code)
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

// ciMsg is a message of thread tid at depth d, from the JSON a fetch or an
// event brings.
func ciMsg(tid, id, role string, d int, parts ...map[string]any) api.Message {
	b, _ := json.Marshal(map[string]any{"id": id, "threadId": tid, "metadata": map[string]any{"depth": d},
		"message": map[string]any{"id": id, "role": role, "parts": parts}})
	var m api.Message
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	return m
}

// ciGenerate has thread tid generate, as the server says it does: a
// question, and the reply streaming with parts so far, between tokens.
func ciGenerate(a *App, tid string, depth int, parts ...map[string]any) {
	a.handleEvent(ev("thread_generating", map[string]any{"id": tid, "isGenerating": true}))
	a.handleEvent(ev("message_added", ciMsg(tid, tid+"-uq", "user", depth, map[string]any{"type": "text", "text": "Go on with the refactor"})))
	a.handleEvent(ev("message_added", ciMsg(tid, tid+"-live", "assistant", depth+1, parts...)))
}

// TestChatIdle measures what a chat window costs while nothing happens in
// it: builds, CPU, allocation and build time a second, frames run as a
// window's (paced at 60 Hz, not drawn: a GPU draws a window's), the
// clock the wall's. CI_MODE picks one state (all by default):
//
//   - idle: a chat open, nothing generating; it should ask for nothing;
//   - gen: the open chat generating, between tokens (the reply streaming,
//     its last text part open);
//   - think: the open chat generating, reasoning, no text yet;
//   - task: the open chat generating, a Task tool running;
//   - side: a chat open, idle, while another generates in the sidebar;
//   - goal: a chat open, idle, with a goal set (its indicator pulses).
//
// CI_BG=1 puts the window behind another app; CI_SECS (10) is how long
// each state is measured; MYGO_ANIM_TRACE names what asks for frames.
func TestChatIdle(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	secs := 10
	if n, _ := strconv.Atoi(os.Getenv("CI_SECS")); n > 0 {
		secs = n
	}
	for _, mode := range []string{"idle", "gen", "think", "task", "side", "goal"} {
		if m := os.Getenv("CI_MODE"); m != "" && !strings.Contains(","+m+",", ","+mode+",") {
			continue
		}
		a, snaps := tlApp(40, 4)
		a.client = api.NewClient(ciFake(t))
		type postedFn struct {
			fn     func()
			redraw bool
		}
		posted := make(chan postedFn, 1<<16)
		var postBy hiReqKinds // CI_POSTTRACE: who posts work that redraws
		postTrace := os.Getenv("CI_POSTTRACE") != ""
		a.post = func(fn func()) {
			if postTrace {
				postBy.add(hiCaller())
			}
			posted <- postedFn{fn, true}
		}
		a.postQuiet = func(fn func()) { posted <- postedFn{fn, false} }
		builds := 0
		var buildTime time.Duration
		buildLog := os.Getenv("CI_BUILDLOG") != "" // when each build ran, in the second
		tt := ui.NewTester(func(c *ui.Context) {
			builds++
			if buildLog {
				t.Logf("build at %v (%03dms)", c.Now().Format("05.000"), c.Now().Nanosecond()/1e6)
			}
			s := time.Now()
			a.View(c)
			buildTime += time.Since(s)
		}, 1440, 900)
		tt.SetRefreshRate(60)
		tt.SetPaced(true)
		tt.SetRendering(false)
		tlOpen(a, snaps, "t0")
		depth := len(snaps["t0"].Messages)
		switch mode {
		case "gen":
			ciGenerate(a, "t0", depth,
				map[string]any{"type": "reasoning", "state": "done", "text": "Looking at the module first."},
				map[string]any{"type": "tool-Read", "toolCallId": "ci-r1", "state": "output-available",
					"input": map[string]any{"file_path": "/src/a.go"}, "output": strings.Repeat("package a\n", 20)},
				map[string]any{"type": "text", "state": "streaming", "text": "The module reads its config twice; I will"})
		case "think":
			ciGenerate(a, "t0", depth, map[string]any{"type": "reasoning", "state": "streaming", "text": "Let me look at"})
		case "task":
			ciGenerate(a, "t0", depth,
				map[string]any{"type": "text", "state": "done", "text": "I will ask a subagent to explore."},
				map[string]any{"type": "tool-Task", "toolCallId": "ci-task", "state": "input-available",
					"input": map[string]any{"description": "Explore the module", "prompt": "look around", "subagent_type": "Explore"}})
		case "goal":
			a.cvIndThread("t0").goal = &api.CVIndGoal{Condition: "Tests pass", SetAt: 1}
		case "side":
			ciGenerate(a, "t1", len(snaps["t1"].Messages),
				map[string]any{"type": "text", "state": "streaming", "text": "Working on it"})
		}
		tt.Frame()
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
		if os.Getenv("CI_BG") != "" {
			tt.SetFocused(false)
			mode += "-bg"
		}
		run(2 * time.Second)
		if p := os.Getenv("CI_PROF"); p != "" {
			f, _ := os.Create(p + "." + mode)
			pprof.StartCPUProfile(f)
		}
		var ms0, ms1 runtime.MemStats
		runtime.ReadMemStats(&ms0)
		b0, bt0, c0 := builds, buildTime, hiCPU()
		w0 := time.Now()
		run(time.Duration(secs) * time.Second)
		wall := time.Since(w0)
		cpu := hiCPU() - c0
		runtime.ReadMemStats(&ms1)
		if os.Getenv("CI_PROF") != "" {
			pprof.StopCPUProfile()
		}
		ws := wall.Seconds()
		t.Log(fmt.Sprintf("%-8s %.0fs: builds/s %.1f, cpu %.1f%%, alloc/s %.0f KB, build ms/s %.1f, texts %d",
			mode, ws, float64(builds-b0)/ws, 100*cpu.Seconds()/ws,
			float64(ms1.TotalAlloc-ms0.TotalAlloc)/1024/ws, float64((buildTime-bt0).Microseconds())/1000/ws, len(tt.Texts())))
		for k, n := range postBy.snapshot() {
			t.Logf("%-8s posts %6d  %s", mode, n, k)
		}
		if os.Getenv("CI_TEXTS") != "" {
			t.Logf("%s texts: %q", mode, tt.Texts())
		}
		a.Close()
	}
}
