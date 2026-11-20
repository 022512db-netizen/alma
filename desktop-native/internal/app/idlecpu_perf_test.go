package app

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/pprof"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// icSloanThread is a chat of Sloan's shape (Discord, 2026-11-21): 75
// messages, 1962 tool calls (155 in the biggest message), ~6.5 MB of
// output, mostly Read of source text; thinking signed by Anthropic and
// stamped with its duration, and a Task whose calls nest under it.
func icSloanThread(tid string, stuck bool) *api.ThreadWithMessages {
	compacted := os.Getenv("TL_COMPACT") != ""
	s := &api.ThreadWithMessages{Thread: api.Thread{ID: tid, Title: "Big"}}
	line := "\tif err := doSomething(ctx, value); err != nil { return fmt.Errorf(\"wrap: %w\", err) }\n"
	tools := 0
	add := func(m map[string]any) {
		b, _ := json.Marshal(m)
		var d api.Message
		if err := json.Unmarshal(b, &d); err != nil {
			panic(err)
		}
		s.Messages = append(s.Messages, d)
	}
	for i := 0; i < 37; i++ {
		add(map[string]any{"id": fmt.Sprintf("u%d", i), "threadId": tid, "metadata": map[string]any{"depth": 2 * i},
			"message": map[string]any{"id": fmt.Sprintf("u%d", i), "role": "user", "parts": []any{map[string]any{"type": "text", "text": fmt.Sprintf("Question %d", i)}}}})
		n := 50
		if i == 20 {
			n = 155
		}
		if i == 36 {
			n = 1962 - tools
		}
		var parts []any
		task := fmt.Sprintf("task%d", i)
		for k := 0; k < n; k++ {
			if k%6 == 0 {
				parts = append(parts, map[string]any{"type": "reasoning", "state": "done", "text": "Let me look at the next file.",
					"reasoningDurationMs": 1200, "providerMetadata": map[string]any{"anthropic": map[string]any{"signature": strings.Repeat("Sig", 100)}}})
			}
			p := map[string]any{"type": "tool-Read", "toolCallId": fmt.Sprintf("r%d-%d", i, k), "state": "output-available",
				"input": map[string]any{"file_path": fmt.Sprintf("/src/pkg/file%d.go", k)}, "startedAt": 1.7e12, "durationMs": 40}
			lines := 36
			if k == 3 {
				lines = 400 // ~36 KB
			}
			var b strings.Builder
			for l := 0; l < lines; l++ {
				fmt.Fprintf(&b, "%6d\t%s", l+1, line)
			}
			if compacted {
				b.WriteString("\n\n[alma compacted 1234 chars]")
			}
			p["output"] = b.String()
			if i%5 == 0 && k > n/2 {
				p["parentToolCallId"] = task
			}
			if k == n/2 && i%5 == 0 {
				p = map[string]any{"type": "tool-Task", "toolCallId": task, "state": "output-available",
					"input": map[string]any{"description": "explore", "prompt": "look around"}, "output": "done"}
			}
			if stuck && i == 36 && k == n-1 {
				p["state"] = "input-available" // a turn cut off mid-call
				delete(p, "output")
			}
			parts = append(parts, p)
			tools++
		}
		parts = append(parts, map[string]any{"type": "text", "state": "done", "text": ltMarkdownPerf(i)})
		add(map[string]any{"id": fmt.Sprintf("a%d", i), "threadId": tid, "metadata": map[string]any{"depth": 2*i + 1},
			"message": map[string]any{"id": fmt.Sprintf("a%d", i), "role": "assistant", "parts": parts}})
	}
	add(map[string]any{"id": "u-last", "threadId": tid, "metadata": map[string]any{"depth": 74},
		"message": map[string]any{"id": "u-last", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "and?"}}}})
	return s
}

// TestBigThreadIdle opens such a chat, lets it settle, then counts the
// frames the window asks for over five idle seconds and times a frame.
func TestBigThreadIdle(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	modes := []string{"bottom", "top", "stuck", "rails", "tools", "hover"}
	for _, mode := range modes {
		if k := os.Getenv("TL_MODE"); k != "" && k != mode {
			continue
		}
		a, _ := tlApp(1, 0)
		snaps := map[string]*api.ThreadWithMessages{"t0": icSloanThread("t0", mode == "stuck")}
		snaps["t0"].Thread = a.threads[0]
		builds := 0
		tt := ui.NewTester(func(c *ui.Context) { builds++; a.View(c) }, 1440, 900)
		tt.SetRefreshRate(120)
		tlOpen(a, snaps, "t0")
		tt.Frame()
		if mode == "top" {
			for i := 0; i < 60; i++ {
				tt.Wheel(500, 450, 0, 2000)
				tt.Frame()
			}
		}
		switch mode {
		case "rails":
			for _, st := range a.msgState().segs {
				st.timeline = true
			}
			tt.Frame()
		case "tools":
			a.artS().open, a.artS().tab = true, artTabTools
			tt.Frame()
		case "hover":
			for x := 0; x < 20; x++ {
				tt.Move(300+float32(x)*10, 300+float32(x)*20)
				tt.Frame()
			}
		}
		tt.Advance(3 * time.Second)
		b0 := builds
		start := time.Now()
		tt.Advance(5 * time.Second)
		wall := time.Since(start)
		idle := builds - b0
		if p := os.Getenv("TL_PROF"); p != "" {
			f, _ := os.Create(p + "." + mode)
			pprof.StartCPUProfile(f)
		}
		fs := time.Now()
		for i := 0; i < 30; i++ {
			if mode == "hover" {
				tt.Move(300+float32(i%7)*15, 300+float32(i%11)*30)
			}
			tt.Frame()
		}
		fw := time.Since(fs) / 30
		if os.Getenv("TL_PROF") != "" {
			pprof.StopCPUProfile()
		}
		tx := tt.Texts()
		if len(tx) > 40 {
			tx = tx[:12]
		}
		t.Logf("texts: %q", tx)
		t.Logf("%-6s idle 5s: builds=%d pending=%v wall=%v; a frame %v", mode, idle, tt.FramePending(), wall.Round(time.Millisecond), fw.Round(time.Microsecond))
	}
}

// TestBigThreadRawCost times the per-part raw lookups the list makes as
// it draws, over the whole chat once.
func TestBigThreadRawCost(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	s := icSloanThread("t0", false)
	a := New()
	start := time.Now()
	n := 0
	for i := range s.Messages {
		m := &s.Messages[i]
		d := a.msgDerive(m, false)
		for gi := range d.groups {
			for pi := range d.groups[gi].phases {
				msgThinkSeconds(m, &d.groups[gi].phases[pi])
				n++
			}
		}
	}
	t.Logf("derive + think seconds over %d phases: %v", n, time.Since(start))
	start = time.Now()
	for i := range s.Messages {
		msgAcpChildren(&s.Messages[i], "task0")
	}
	t.Logf("acp children scan: %v", time.Since(start))
}

// TestBigThreadLive drives the real App against a live server (ALMA_URL)
// with a big thread (IC_THREAD) open, and reports the CPU the process
// burns over IC_SECS idle seconds, frames drawn at 60 Hz when asked for.
func TestBigThreadLive(t *testing.T) {
	base, tid := os.Getenv("ALMA_URL"), os.Getenv("IC_THREAD")
	if base == "" || tid == "" {
		t.Skip("ALMA_URL / IC_THREAD not set")
	}
	var mu sync.Mutex
	var posted []func()
	a := New()
	a.post = func(f func()) { mu.Lock(); posted = append(posted, f); mu.Unlock() }
	drain := func() int {
		mu.Lock()
		q := posted
		posted = nil
		mu.Unlock()
		for _, f := range q {
			f()
		}
		return len(q)
	}
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) { builds++; a.View(c) }, 1440, 900)
	a.Connect(base)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(a.threads) == 0 {
		drain()
		tt.Frame()
		time.Sleep(50 * time.Millisecond)
	}
	a.navigate(tid)
	settle := time.Now().Add(15 * time.Second)
	for time.Now().Before(settle) {
		drain()
		tt.Frame()
		time.Sleep(16 * time.Millisecond)
	}
	ts := a.states[tid]
	if ts == nil || ts.data == nil {
		t.Fatalf("thread did not load")
	}
	t.Logf("loaded %d messages", len(ts.data.Messages))
	secs := 20
	if s := os.Getenv("IC_SECS"); s != "" {
		fmt.Sscan(s, &secs)
	}
	if p := os.Getenv("TL_PROF"); p != "" {
		f, _ := os.Create(p)
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	idle := func(label string) {
		var r0, r1 syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &r0)
		b0, posts, fetches := builds, 0, 0
		last := a.states[tid].lastApplied
		end := time.Now().Add(time.Duration(secs) * time.Second)
		for time.Now().Before(end) {
			posts += drain()
			if la := a.states[tid].lastApplied; la != last {
				last = la
				fetches++
			}
			tt.Advance(16 * time.Millisecond) // the clock moves as a window's
			time.Sleep(16 * time.Millisecond)
		}
		syscall.Getrusage(syscall.RUSAGE_SELF, &r1)
		cpu := time.Duration(r1.Utime.Nano()-r0.Utime.Nano()) + time.Duration(r1.Stime.Nano()-r0.Stime.Nano())
		t.Logf("%-18s idle %ds: cpu=%v (%.0f%%) builds=%d posts=%d fetches=%d", label, secs, cpu.Round(time.Millisecond),
			100*cpu.Seconds()/float64(secs), builds-b0, posts, fetches)
	}
	idle("1440x900")
	tt.Move(900, 500)
	tt.Advance(time.Second)
	idle("hover list")
	for _, sz := range [][2]int{{1200, 800}, {1728, 1080}, {1000, 700}, {2560, 1400}, {1512, 945}} {
		tt.SetSize(sz[0], sz[1])
		tt.Frame()
		tt.Advance(2 * time.Second)
		idle(fmt.Sprintf("%dx%d", sz[0], sz[1]))
	}
	tt.Wheel(900, 500, 0, -3000)
	tt.Advance(2 * time.Second)
	idle("scrolled up")
}
