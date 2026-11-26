package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// twoStreamsMsg is an assistant turn that edited a file: a line of text
// and a finished Edit call whose old and new strings are lines long.
func twoStreamsMsg(thread, id string, depth, lines int) api.Message {
	var o, n strings.Builder
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&o, "\tfmt.Println(\"line %d of %s\", x%d)\n", i, id, i)
		if i%7 == 0 {
			fmt.Fprintf(&n, "\tlog.Printf(\"changed %d of %s\", y%d)\n", i, id, i)
		} else {
			fmt.Fprintf(&n, "\tfmt.Println(\"line %d of %s\", x%d)\n", i, id, i)
		}
	}
	raw, _ := json.Marshal(map[string]any{
		"id": id, "threadId": thread,
		"message": map[string]any{"id": id, "role": "assistant", "parts": []any{
			map[string]any{"type": "text", "text": "Edited the file " + id + "."},
			map[string]any{"type": "tool-Edit", "toolCallId": "call-" + id, "state": "output-available",
				"input":  map[string]any{"file_path": "/src/" + id + ".go", "old_string": o.String(), "new_string": n.String()},
				"output": "ok"},
		}},
		"metadata": map[string]any{"depth": depth},
	})
	var m api.Message
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	return m
}

// tangcuyu (Discord, 2026-11-26): with two chats generating at once, both
// editing files, switching between them froze the window for about ten
// seconds. Switching against a server slow to answer (two generations
// keep it busy): no request may hold the window's thread.
func TestSwitchWithBusyServerDoesNotBlock(t *testing.T) {
	var mu sync.Mutex
	paths := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
			return
		}
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	threads := []string{"t1", "t2"}
	a.threads = nil
	for _, id := range threads {
		a.threads = append(a.threads, api.Thread{ID: id, Title: id, UpdatedAt: time.Now().UTC().Format(time.RFC3339), IsGenerating: true})
		ts := a.state(id)
		ts.data = &api.ThreadWithMessages{Thread: api.Thread{ID: id, Title: id}}
		for i := 0; i < 20; i++ {
			mid := fmt.Sprintf("%s-m%d", id, i)
			if i%2 == 0 {
				m := mustMsg(mid, "user", "Change "+mid, i)
				m.ThreadID = id
				ts.data.Messages = append(ts.data.Messages, m)
			} else {
				ts.data.Messages = append(ts.data.Messages, twoStreamsMsg(id, mid, i, 40))
			}
		}
		a.generating[id] = true
	}
	a.current = "t1"
	tt := ui.NewTester(a.View, 1100, 760)
	var worst time.Duration
	worstAt := ""
	for i := 0; i < 30; i++ {
		if i%5 == 4 {
			next := "t2"
			if a.current == "t2" {
				next = "t1"
			}
			s := time.Now()
			a.navigate(next)
			if d := time.Since(s); d > worst {
				worst, worstAt = d, "navigate"
			}
		}
		s := time.Now()
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if d := time.Since(s); d > worst {
			worst, worstAt = d, fmt.Sprint("frame ", i)
		}
	}
	mu.Lock()
	t.Logf("requests: %v", paths)
	mu.Unlock()
	t.Logf("worst %v at %s", worst, worstAt)
	if worst > time.Second {
		t.Fatalf("the window's thread waited %v on the server (%s)", worst, worstAt)
	}
}

// twoStreamsTurn is a live turn that has made k edits so far, each a
// finished Edit call of lines lines, and is writing a line of text.
func twoStreamsTurn(thread string, k, lines int) api.Message {
	m := twoStreamsMsg(thread, thread+"-live", 1, lines)
	parts := []api.Part{}
	for i := 0; i < k; i++ {
		e := twoStreamsMsg(thread, fmt.Sprintf("%s-e%d", thread, i), 1, lines).Message.Parts[1]
		parts = append(parts, api.Part{Type: "text", Text: fmt.Sprintf("Next, change %d.", i), State: "done"}, e)
	}
	m.Message.Parts = append(parts, api.Part{Type: "text", Text: "Now ", State: "streaming"})
	return m
}

// The cause: an agent turn edits many files, one message holds every
// Edit, and a live turn keeps its rail open, each Edit's diff shown. A
// chat opened anew had no rows from the last frame to cull by, so every
// switch laid out every diff again (msg_toolcull.go). Switching between
// two such live turns must not.
func TestSwitchBetweenTwoLongEditTurns(t *testing.T) {
	a, _ := liveApp()
	k, lines := 120, 200
	if os.Getenv("SWITCH_BIG") != "" {
		k, lines = 300, 300
	}
	threads := []string{"t1", "t2"}
	a.threads = nil
	for _, id := range threads {
		a.threads = append(a.threads, api.Thread{ID: id, Title: id, UpdatedAt: time.Now().UTC().Format(time.RFC3339)})
		ts := a.state(id)
		ts.data = &api.ThreadWithMessages{Thread: api.Thread{ID: id, Title: id}}
		u := mustMsg(id+"-u", "user", "Refactor everything", 0)
		u.ThreadID = id
		ts.data.Messages = append(ts.data.Messages, u)
		a.handleEvent(ev("thread_generating", map[string]any{"id": id, "isGenerating": true}))
		a.handleEvent(ev("message_added", twoStreamsTurn(id, k, lines)))
	}
	a.current = "t1"
	var builds []time.Duration
	tt := ui.NewTester(func(c *ui.Context) { s := time.Now(); a.View(c); builds = append(builds, time.Since(s)) }, 1100, 760)
	tt.Frame()
	var steady, switched, steadyF, switchedF []time.Duration
	seq := map[string]int{}
	for i := 0; i < 80; i++ {
		for _, id := range threads {
			seq[id]++
			a.handleEvent(ev("message_delta", map[string]any{"messageId": id + "-live", "threadId": id, "deltas": []map[string]any{
				{"type": "text_append", "seq": seq[id], "partIndex": 2 * k, "text": "more "},
			}}))
		}
		sw := i > 0 && i%10 == 0
		if sw {
			next := "t2"
			if a.current == "t2" {
				next = "t1"
			}
			a.openThread(next)
		}
		builds = builds[:0]
		s := time.Now()
		tt.Advance(16 * time.Millisecond)
		f := time.Since(s)
		if len(builds) == 0 {
			continue
		}
		if sw && i == 10 {
			// the first look at t2 builds it whole: nothing of it was laid out yet
			t.Logf("first entry into t2: build %v, frame %v", builds[0], f)
		} else if sw {
			t.Logf("switch to %s: build %v, frame %v (%d builds)", a.current, builds[0], f, len(builds))
			switched, switchedF = append(switched, builds[0]), append(switchedF, f)
		} else if i > 2 && i%10 > 2 {
			steady, steadyF = append(steady, builds[0]), append(steadyF, f)
		}
	}
	if !tt.HasText("more more") {
		t.Fatalf("the live turn is not shown")
	}
	// The rows near the end are built: the last Edit shows its file.
	lastEdit := fmt.Sprintf("%s-e%d", a.current, k-1)
	shown := false
	for _, s := range tt.Texts() {
		shown = shown || strings.Contains(s, lastEdit)
	}
	if !shown {
		t.Fatalf("the last Edit (%s) is not shown: %q", lastEdit, tt.Texts())
	}
	most := func(ds []time.Duration) (m time.Duration) {
		for _, d := range ds {
			m = max(m, d)
		}
		return m
	}
	avg := func(ds []time.Duration) (s time.Duration) {
		for _, d := range ds {
			s += d
		}
		return s / time.Duration(max(len(ds), 1))
	}
	t.Logf("%d edits of %d lines: steady build %v (frame %v); switch build avg %v max %v (frame avg %v max %v); w6Diffs %d (%d bytes)",
		k, lines, avg(steady), avg(steadyF), avg(switched), most(switched), avg(switchedF), most(switchedF), len(w6Diffs), w6DiffBytes)
	// Before the fix every switch took a frame of ~1 s here (~4 s at
	// SWITCH_BIG): each laid out all 120 diffs again.
	if os.Getenv("SWITCH_NOASSERT") == "" && most(switchedF) > 300*time.Millisecond {
		t.Fatalf("a switch took a frame of %v", most(switchedF))
	}
}
