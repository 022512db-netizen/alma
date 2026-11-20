package app

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/pprof"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// tlTurn is one agent turn: a question, then a reply of reasoning, tool
// calls with real-sized outputs and a Markdown answer.
func tlTurn(tid string, i int) []api.Message {
	d0, d1 := 2*i, 2*i+1
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	u := api.Message{ID: fmt.Sprintf("%s-u%d", tid, i), ThreadID: tid,
		Message:  api.UIMessage{ID: fmt.Sprintf("%s-u%d", tid, i), Role: "user", Parts: []api.Part{{Type: "text", Text: fmt.Sprintf("Question %d: what about the next step?", i)}}},
		Metadata: api.Meta{Depth: &d0}}
	parts := []api.Part{
		{Type: "reasoning", State: "done", Text: strings.Repeat(fmt.Sprintf("Thinking about turn %d. ", i), 8)},
		{Type: "tool-Read", ToolCallID: fmt.Sprintf("%s-r%d", tid, i), State: "output-available",
			Input: raw(map[string]any{"file_path": fmt.Sprintf("/src/file%d.go", i)}), Output: raw(strings.Repeat("package main\n", 20))},
		{Type: "tool-Bash", ToolCallID: fmt.Sprintf("%s-b%d", tid, i), State: "output-available",
			Input: raw(map[string]any{"command": "go test ./..."}), Output: raw(map[string]any{"stdout": strings.Repeat("ok  \tpkg\t0.1s\n", 30), "exitCode": 0})},
		{Type: "tool-Grep", ToolCallID: fmt.Sprintf("%s-g%d", tid, i), State: "output-available",
			Input: raw(map[string]any{"pattern": "TODO"}), Output: raw("a.go:1: TODO\nb.go:2: TODO\n")},
	}
	for k := 0; k < tlTools; k++ {
		switch k % 4 {
		case 0:
			parts = append(parts, api.Part{Type: "tool-Bash", ToolCallID: fmt.Sprintf("%s-xb%d-%d", tid, i, k), State: "output-available",
				Input: raw(map[string]any{"command": "go build ./..."}), Output: raw(map[string]any{"stdout": strings.Repeat("compiling package with a long line of output here\n", tlBashLines), "exitCode": 0})})
		case 1:
			parts = append(parts, api.Part{Type: "tool-Edit", ToolCallID: fmt.Sprintf("%s-xe%d-%d", tid, i, k), State: "output-available",
				Input: raw(map[string]any{"file_path": "/src/a.go", "old_string": strings.Repeat("old line\n", 20), "new_string": strings.Repeat("new line\n", 25)}), Output: raw("ok")})
		case 2:
			parts = append(parts, api.Part{Type: "tool-Read", ToolCallID: fmt.Sprintf("%s-xr%d-%d", tid, i, k), State: "output-available",
				Input: raw(map[string]any{"file_path": "/src/b.go"}), Output: raw(strings.Repeat("func f() { return }\n", 200))})
		case 3:
			parts = append(parts, api.Part{Type: "text", State: "done", Text: "Now let me check the next thing."})
		}
	}
	parts = append(parts, api.Part{Type: "text", State: "done", Text: ltMarkdownPerf(i)})
	a := api.Message{ID: fmt.Sprintf("%s-a%d", tid, i), ThreadID: tid,
		Message:  api.UIMessage{ID: fmt.Sprintf("%s-a%d", tid, i), Role: "assistant", Parts: parts},
		Metadata: api.Meta{Depth: &d1}}
	return []api.Message{u, a}
}

var tlTools, tlBashLines = 0, 30

func ltMarkdownPerf(i int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Answer %d\n\nHere is the **plan** for step %d, with `inline code` and a [link](https://example.com/%d).\n\n", i, i, i)
	for k := 0; k < 4; k++ {
		fmt.Fprintf(&b, "%d. Item %d of turn %d: lorem ipsum dolor sit amet, consectetur adipiscing elit.\n", k+1, k, i)
	}
	b.WriteString("\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nfunc main() {\n\tfmt.Println(1)\n}\n```\n")
	return b.String()
}

// tlApp is a window with nThreads chats in projects of up to 25, each of
// turns turns; every chat's messages are ready (as a fetch would bring).
func tlApp(nThreads, turns int) (*App, map[string]*api.ThreadWithMessages) {
	a := New()
	a.threadsReady = true
	a.connected = true
	a.sb.wsAsked = true
	now := time.Now().UTC()
	snaps := map[string]*api.ThreadWithMessages{}
	for p := 0; p*25 < nThreads; p++ {
		a.sb.workspaces = append(a.sb.workspaces, api.Workspace{ID: fmt.Sprintf("w%d", p), Path: fmt.Sprintf("/src/proj%d", p), Name: fmt.Sprintf("proj%d", p), ShowInList: true})
	}
	for i := 0; i < nThreads; i++ {
		ws := fmt.Sprintf("w%d", i/25)
		id := fmt.Sprintf("t%d", i)
		th := api.Thread{ID: id, Title: fmt.Sprintf("Chat number %d here", i), WorkspaceID: &ws,
			CreatedAt: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339), UpdatedAt: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)}
		a.threads = append(a.threads, th)
		s := &api.ThreadWithMessages{Thread: th}
		for k := 0; k < turns; k++ {
			for _, m := range tlTurn(id, k) {
				// As a fetch brings it: each part keeps its raw JSON.
				b, _ := json.Marshal(m)
				var d api.Message
				_ = json.Unmarshal(b, &d)
				s.Messages = append(s.Messages, d)
			}
		}
		snaps[id] = s
	}
	return a, snaps
}

// tlOpen switches to id as a click on its row does; the fetch's answer
// lands at once.
func tlOpen(a *App, snaps map[string]*api.ThreadWithMessages, id string) {
	a.openThread(id)
	ts := a.state(id)
	if ts.data == nil {
		cp := *snaps[id]
		cp.Messages = append([]api.Message(nil), snaps[id].Messages...)
		a.setMessages(ts, &cp, "fetch")
	}
}

type tlResult struct {
	first, settle, idle time.Duration
	frames              int
}

// tlMeasure switches through switches chats and returns the median first
// frame, the median cost of the frames up to 500ms after, and the median
// idle frame.
func tlMeasure(t *testing.T, nThreads, turns, switches int) tlResult {
	a, snaps := tlApp(nThreads, turns)
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) { builds++; a.View(c) }, 1440, 900)
	tt.SetRefreshRate(120)
	if m := os.Getenv("TL_EXPAND"); m != "" {
		a.settingsTree = map[string]any{"ui": map[string]any{"toolCardDefaultExpand": m}}
	}
	tlOpen(a, snaps, "t0")
	if os.Getenv("TL_DOCK") != "" {
		a.artOpen(os.Getenv("TL_DOCK"))
	}
	tt.Frame()
	tt.Advance(time.Second)
	var firsts, settles, idles []time.Duration
	frames := 0
	for s := 1; s <= switches; s++ {
		id := fmt.Sprintf("t%d", s%nThreads)
		if nThreads == 1 {
			id = "t0"
		}
		start := time.Now()
		tlOpen(a, snaps, id)
		tt.Frame()
		firsts = append(firsts, time.Since(start))
		b0 := builds
		start = time.Now()
		tt.Advance(500 * time.Millisecond)
		settles = append(settles, time.Since(start))
		frames += builds - b0
		// An idle frame (a caret blink, a hover).
		start = time.Now()
		tt.Frame()
		idles = append(idles, time.Since(start))
	}
	med := func(d []time.Duration) time.Duration {
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		return d[len(d)/2]
	}
	return tlResult{med(firsts), med(settles), med(idles), frames / switches}
}

// TestTabSwitchCost answers alma-releases#340: is entering a chat slow
// because of how many chats there are, or how much the entered one holds?
// MYGO_PERF=1 runs it (timing-sensitive; run it on mac1).
func TestTabSwitchCost(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	if p := os.Getenv("TL_PROF"); p != "" {
		f, _ := os.Create(p)
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	for _, c := range []struct{ n, turns, tools, bash int }{
		{12, 5, 0, 30}, {42, 5, 0, 30}, {200, 5, 0, 30},
		{42, 5, 20, 30}, {42, 5, 80, 30}, {42, 20, 80, 30}, {42, 5, 20, 2000},
		// Discord (Sloan): 75 messages holding 1974 tool calls, mostly 4 KB Reads.
		{4, 38, 52, 30},
	} {
		if k := os.Getenv("TL_CASE"); k != "" && k != fmt.Sprintf("%d/%d/%d/%d", c.n, c.turns, c.tools, c.bash) {
			continue
		}
		tlTools, tlBashLines = c.tools, c.bash
		r := tlMeasure(t, c.n, c.turns, 8)
		t.Logf("threads=%3d msgs/thread=%4d tools/reply=%3d bash=%4d lines  first=%8v  next500ms=%8v (%d frames)  idle=%8v", c.n, 2*c.turns, c.tools, c.bash, r.first.Round(10*time.Microsecond), r.settle.Round(10*time.Microsecond), r.frames, r.idle.Round(10*time.Microsecond))
	}
}

// TestBigThreadFrames answers Discord (Sloan, 2026-11-20): one chat of 75
// messages and ~2000 tool calls lags while it is open. It stays on that
// chat and times idle frames and wheel scrolling, plain, with the dock on
// its Tools tab, and with every message's activity rail open.
// MYGO_PERF=1 runs it (timing-sensitive; run it on mac1).
func TestBigThreadFrames(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	if p := os.Getenv("TL_PROF"); p != "" {
		f, _ := os.Create(p)
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	tlTools, tlBashLines = 52, 30
	defer func() { tlTools, tlBashLines = 0, 30 }()
	for _, mode := range []string{"plain", "tools", "rails"} {
		if k := os.Getenv("TL_MODE"); k != "" && k != mode {
			continue
		}
		artStatesMu.Lock()
		artStates = map[*App]*artState{}
		artStatesMu.Unlock()
		a, snaps := tlApp(1, 38)
		tt := ui.NewTester(func(c *ui.Context) { a.View(c) }, 1440, 900)
		tt.SetRefreshRate(120)
		tlOpen(a, snaps, "t0")
		tt.Frame()
		tt.Advance(time.Second)
		switch mode {
		case "tools":
			a.artOpen(artTabTools)
			s := a.artS()
			s.threadID, s.wsID = "t0", "w0" // what artBind's fetch brings
		case "rails":
			for _, st := range a.msgState().segs {
				st.timeline = true
			}
		}
		tt.Frame()
		tt.Advance(time.Second)
		if mode == "tools" && !tt.HasText("Tool Runs") {
			s := a.artS()
			t.Fatalf("the Tools tab is not showing: open=%v tab=%q visible=%v ws=%q th=%q cur=%q texts=%q", s.open, s.tab, s.contentVisible, s.wsID, s.threadID, a.current, tt.Texts()[:min(40, len(tt.Texts()))])
		}
		var idles, scrolls []time.Duration
		for i := 0; i < 20; i++ {
			start := time.Now()
			tt.Frame()
			idles = append(idles, time.Since(start))
		}
		for i := 0; i < 60; i++ {
			dy := float32(-120)
			if i >= 30 {
				dy = 120
			}
			tt.Wheel(500, 450, 0, dy)
			if mode == "tools" {
				tt.Wheel(1300, 450, 0, dy)
			}
			start := time.Now()
			tt.Frame()
			scrolls = append(scrolls, time.Since(start))
		}
		med := func(d []time.Duration) (time.Duration, time.Duration) {
			sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
			return d[len(d)/2], d[len(d)*9/10]
		}
		im, ip := med(idles)
		sm, sp := med(scrolls)
		t.Logf("%-6s idle med=%8v p90=%8v  scroll med=%8v p90=%8v", mode, im.Round(10*time.Microsecond), ip.Round(10*time.Microsecond), sm.Round(10*time.Microsecond), sp.Round(10*time.Microsecond))
	}
}
