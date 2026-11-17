//go:build e2e

package app

// A conversation with very many turns ("一个会话太多轮，软件有可能会崩溃
// 退出"): it loads from the server, scrolls top to bottom and back twice,
// streams one more turn, and its memory stays flat across the passes.

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func ltRSS() int64 {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return -1
	}
	kb, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return kb * 1024
}

func ltMem(t *testing.T, what string) (heap uint64, rss int64) {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	rss = ltRSS()
	t.Logf("mem %-22s heapInuse=%6.1fMB heapObjects=%8d rss=%6.1fMB goroutines=%d",
		what, float64(ms.HeapInuse)/1e6, ms.HeapObjects, float64(rss)/1e6, runtime.NumGoroutine())
	return ms.HeapInuse, rss
}

// ltMarkdown is a long assistant answer: headings, lists, a table, code.
func ltMarkdown(i int, big bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Answer %d\n\nHere is the **plan** for step %d, with `inline code` and a [link](https://example.com/%d).\n\n", i, i, i)
	n := 3
	if big {
		n = 40
	}
	for k := 0; k < n; k++ {
		fmt.Fprintf(&b, "%d. Item %d of turn %d: lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor.\n", k+1, k, i)
	}
	b.WriteString("\n| col a | col b | col c |\n|---|---|---|\n")
	for k := 0; k < n/2+1; k++ {
		fmt.Fprintf(&b, "| a%d | b%d | c%d |\n", k, k, k)
	}
	b.WriteString("\n```go\nfunc main() {\n")
	for k := 0; k < n; k++ {
		fmt.Fprintf(&b, "\tfmt.Println(%q, %d)\n", "line", k)
	}
	b.WriteString("}\n```\n\n> A quote to close the answer.\n")
	return b.String()
}

func TestE2ELongThread(t *testing.T) {
	turns := 400
	if s := os.Getenv("LT_TURNS"); s != "" {
		turns, _ = strconv.Atoi(s)
	}
	e := artE2ESetup(t, false)
	a := e.a
	ltMem(t, "setup")
	t0 := time.Now()
	for i := 0; i < turns; i++ {
		artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "user", "parts": []any{
			map[string]any{"type": "text", "text": fmt.Sprintf("Question %d: what about the next step?", i)},
		}}, nil)
		parts := []any{
			map[string]any{"type": "reasoning", "text": strings.Repeat(fmt.Sprintf("Thinking about turn %d. ", i), 8), "state": "done"},
			map[string]any{"type": "tool-Read", "toolCallId": fmt.Sprintf("r%d", i), "state": "output-available",
				"input": map[string]any{"file_path": fmt.Sprintf("/src/file%d.go", i)}, "output": strings.Repeat("package main\n", 20)},
			map[string]any{"type": "tool-Bash", "toolCallId": fmt.Sprintf("b%d", i), "state": "output-available",
				"input": map[string]any{"command": "go test ./..."}, "output": map[string]any{"stdout": strings.Repeat("ok  \tpkg\t0.1s\n", 30), "exitCode": 0}},
			map[string]any{"type": "reasoning", "text": "Now the answer.", "state": "done"},
			map[string]any{"type": "tool-Grep", "toolCallId": fmt.Sprintf("g%d", i), "state": "output-available",
				"input": map[string]any{"pattern": "TODO"}, "output": "a.go:1: TODO\nb.go:2: TODO\n"},
			map[string]any{"type": "text", "text": ltMarkdown(i, i%10 == 0), "state": "done"},
		}
		artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "assistant", "parts": parts}, nil)
	}
	t.Logf("seeded %d messages in %v", 2*turns, time.Since(t0))
	a.fetchThread(e.id)
	e.wait(t, "long thread", func() bool {
		ts := a.states[e.id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) >= 2*turns
	})
	e.idle(1500 * time.Millisecond)
	ts := a.states[e.id]
	shot(t, e.tt, "lt-1-loaded")
	h0, r0 := ltMem(t, "loaded")

	failed := func() {
		if f := a.msgState().failed; len(f) > 0 {
			for id, err := range f {
				t.Errorf("row %s panicked: %s", id, err)
				break
			}
			t.Fatalf("%d rows panicked", len(f))
		}
	}
	// pass scrolls to the top with the wheel and back down, by wheel too.
	pass := func(n int) {
		start := time.Now()
		steps := 0
		for steps < 20000 {
			e.tt.Scroll(640, 400, 0, -1500)
			e.idle(32 * time.Millisecond)
			steps++
			if f, _ := ts.list.Visible(); f == 0 && steps > 3 {
				e.tt.Scroll(640, 400, 0, -5000)
				e.idle(100 * time.Millisecond)
				break
			}
		}
		failed()
		shot(t, e.tt, fmt.Sprintf("lt-%d-top", n+1))
		ltMem(t, fmt.Sprintf("pass %d top (%d steps)", n, steps))
		up := steps
		steps = 0
		for steps < 20000 {
			e.tt.Scroll(640, 400, 0, 1500)
			e.idle(32 * time.Millisecond)
			steps++
			if ts.list.AtEnd() && steps > 3 {
				break
			}
		}
		failed()
		t.Logf("pass %d: %d steps up, %d down in %v", n, up, steps, time.Since(start))
		// And jumps: random far rows, as find/timeline do.
		for k := 0; k < 40; k++ {
			ts.list.ScrollTo((k*7919)%len(ts.data.Messages), ui.Start)
			e.idle(48 * time.Millisecond)
		}
		ts.list.ScrollToEnd()
		e.idle(500 * time.Millisecond)
		failed()
	}
	pass(1)
	h1, r1 := ltMem(t, "after pass 1")
	pass(2)
	h2, r2 := ltMem(t, "after pass 2")

	// Stream one more turn at the end.
	a.send("One more question")
	sawGen := false
	deadline := time.Now().Add(90 * time.Second)
	done := false
	for !done {
		if time.Now().After(deadline) {
			t.Logf("tail: %s", ltTailText(ts))
			t.Fatalf("reply not streamed (generating=%v)", a.generating[e.id])
		}
		e.idle(16 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
		if a.generating[e.id] {
			sawGen = true
			continue
		}
		for i := len(ts.data.Messages) - 1; i >= 0 && i >= len(ts.data.Messages)-4; i-- {
			if m := &ts.data.Messages[i]; m.Role() == "assistant" && strings.Contains(messageText(m), "native") {
				done = true
			}
		}
	}
	t.Logf("tail: %s", ltTailText(ts))
	e.idle(1000 * time.Millisecond)
	failed()
	shot(t, e.tt, "lt-4-streamed")
	h3, r3 := ltMem(t, "after stream")
	t.Logf("sawGenerating=%v heap: loaded %.1f → p1 %.1f → p2 %.1f → stream %.1f MB; rss %.1f → %.1f → %.1f → %.1f MB",
		sawGen, float64(h0)/1e6, float64(h1)/1e6, float64(h2)/1e6, float64(h3)/1e6,
		float64(r0)/1e6, float64(r1)/1e6, float64(r2)/1e6, float64(r3)/1e6)
	// A second pass must not keep what the first built: the list recycles.
	if h2 > h1+h1/4+64<<20 {
		t.Fatalf("heap grew across passes: %d → %d", h1, h2)
	}
}

func ltTailText(ts *threadState) string {
	var b strings.Builder
	ms := ts.data.Messages
	for i := max(0, len(ms)-5); i < len(ms); i++ {
		txt := messageText(&ms[i])
		if len(txt) > 60 {
			txt = txt[:60]
		}
		fmt.Fprintf(&b, "\n  [%d] %s %s %q", i, ms[i].ID, ms[i].Role(), txt)
	}
	return b.String()
}

// TestE2ELongThreadAgentRun: one turn whose agent runs hundreds of steps,
// streamed in live (the parts grow as the socket writes them), then the
// turn ends; the row is not rebuilt from scratch on every step forever.
func TestE2ELongThreadAgentRun(t *testing.T) {
	steps := 300
	if s := os.Getenv("LT_STEPS"); s != "" {
		steps, _ = strconv.Atoi(s)
	}
	e := artE2ESetup(t, false)
	a := e.a
	a.generating[e.id] = true
	ltMem(t, "setup")
	var parts []api.Part
	var worst time.Duration
	for i := 0; i < steps; i++ {
		parts = append(parts,
			api.Part{Type: "reasoning", Text: strings.Repeat(fmt.Sprintf("Step %d thinking. ", i), 6), State: "done"},
			w5Tool("Bash", fmt.Sprintf("b%d", i), "output-available", map[string]any{"command": fmt.Sprintf("go test ./pkg%d", i)}),
			w5Text(ltMarkdown(i, i%25 == 0)))
		ps := append([]api.Part(nil), parts...)
		st := time.Now()
		w5Set(e, w5User("u1", "Do the whole migration"), w5Asst("a1", nil, ps...))
		e.idle(32 * time.Millisecond)
		if d := time.Since(st); d > worst {
			worst = d
		}
		if i%50 == 49 {
			ltMem(t, fmt.Sprintf("step %d (worst %v)", i+1, worst))
			if f := a.msgState().failed; len(f) > 0 {
				t.Fatalf("row panicked: %v", f)
			}
		}
	}
	shot(t, e.tt, "lt-agent-live")
	a.generating[e.id] = false
	w5Set(e, w5User("u1", "Do the whole migration"), w5Asst("a1", nil, append(parts, w5Text("All done."))...))
	e.idle(1000 * time.Millisecond)
	ts := e.a.states[e.id]
	ts.list.ScrollTo(0, ui.Start)
	e.idle(300 * time.Millisecond)
	for k := 0; k < 2000 && !ts.list.AtEnd(); k++ {
		e.tt.Scroll(640, 400, 0, 1500)
		e.idle(32 * time.Millisecond)
	}
	if f := a.msgState().failed; len(f) > 0 {
		t.Fatalf("row panicked: %v", f)
	}
	shot(t, e.tt, "lt-agent-done")
	ltMem(t, fmt.Sprintf("done (worst step %v)", worst))
}

// TestE2ELongThreadHeavy: many turns whose tools carry huge outputs (a
// 10 MB grep, a 2 MB build log, as real threads hold), every activity
// rail open and every tool row expanded, scrolled through.
func TestE2ELongThreadHeavy(t *testing.T) {
	turns := 120
	if s := os.Getenv("LT_HEAVY_TURNS"); s != "" {
		turns, _ = strconv.Atoi(s)
	}
	e := artE2ESetup(t, false)
	a := e.a
	ui, _ := a.settingsTree["ui"].(map[string]any)
	if ui == nil {
		ui = map[string]any{}
		a.settingsTree["ui"] = ui
	}
	ui["toolCardDefaultExpand"] = "always"
	grep := strings.Repeat("src/some/deep/path/file.go:123: matched line with 中文 and emoji 🚀 TODO\n", 10<<20/80)
	bash := strings.Repeat("\x1b[32mok\x1b[0m  \tgithub.com/x/y/pkg\t0.123s 中文 ✓\n", 2<<20/50)
	ltMem(t, "setup")
	for i := 0; i < turns; i++ {
		artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "user", "parts": []any{
			map[string]any{"type": "text", "text": fmt.Sprintf("Question %d", i)},
		}}, nil)
		parts := []any{
			map[string]any{"type": "reasoning", "text": "Thinking.", "state": "done"},
		}
		for k := 0; k < 6; k++ {
			out := any(strings.Repeat("line\n", 50))
			name := "Read"
			switch {
			case i%15 == 0 && k == 0:
				out, name = grep, "Grep"
			case i%15 == 7 && k == 1:
				out, name = map[string]any{"stdout": bash, "exitCode": 0}, "Bash"
			case k%2 == 1:
				out, name = map[string]any{"stdout": strings.Repeat("ok\n", 40), "exitCode": 0}, "Bash"
			}
			parts = append(parts, map[string]any{"type": "tool-" + name, "toolCallId": fmt.Sprintf("t%d-%d", i, k), "state": "output-available",
				"input": map[string]any{"command": "go test ./...", "pattern": "TODO", "file_path": "/src/a.go"}, "output": out})
		}
		parts = append(parts, map[string]any{"type": "text", "text": ltMarkdown(i, false), "state": "done"})
		artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "assistant", "parts": parts}, nil)
	}
	a.fetchThread(e.id)
	e.wait(t, "heavy thread", func() bool {
		ts := a.states[e.id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) >= 2*turns
	})
	ts := a.states[e.id]
	openAll := func() {
		for _, st := range a.msgState().segs {
			st.timeline = true
		}
	}
	e.idle(500 * time.Millisecond)
	ltMem(t, "loaded")
	var worst time.Duration
	if f := os.Getenv("LT_PROF"); f != "" {
		pf, err := os.Create(f)
		if err != nil {
			t.Fatal(err)
		}
		pprof.StartCPUProfile(pf)
		defer func() { pprof.StopCPUProfile(); pf.Close() }()
	}
	for pass := 0; pass < 2; pass++ {
		ts.list.ScrollTo(0, ltStart)
		e.idle(100 * time.Millisecond)
		if first, _ := ts.list.Visible(); first != 0 {
			t.Fatalf("ScrollTo(0) left first visible row %d", first)
		}
		steps := 0
		for k := 0; k < 6000 && !ts.list.AtEnd(); k++ {
			st := time.Now()
			openAll()
			e.tt.Scroll(640, 400, 0, 1200)
			e.idle(32 * time.Millisecond)
			steps++
			if d := time.Since(st); d > worst {
				worst = d
			}
			if f := a.msgState().failed; len(f) > 0 {
				t.Fatalf("row panicked: %v", f)
			}
		}
		shot(t, e.tt, fmt.Sprintf("lt-heavy-%d", pass))
		ltMem(t, fmt.Sprintf("heavy pass %d (%d steps, worst %v)", pass, steps, worst))
	}
}

var ltStart = ui.Start
