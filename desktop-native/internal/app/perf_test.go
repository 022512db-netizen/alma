package app

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// richReply is a message in the shape real replies take: prose, a list,
// a table and code.
const richReply = "Here is **a detailed answer** with `inline code`, a [link](https://alma.now) and more prose so the paragraph wraps across several lines in the chat column.\n\n" +
	"1. First item with some words\n2. Second item\n3. Third item\n\n" +
	"| Name | Value |\n|---|---|\n| alpha | 1 |\n| beta | 2 |\n\n" +
	"```go\nfunc main() {\n\tfor i := 0; i < 10; i++ {\n\t\tfmt.Println(i)\n\t}\n}\n```\n\nAnd a closing paragraph."

// TestFrameBudget streams a reply into a 120-message thread, one word per
// 120 Hz frame, and checks what each frame costs on the CPU (build,
// layout, paint) against the 8.3 ms a 120 Hz refresh allows.
// MYGO_PERF=1 runs it (it is timing-sensitive; run it on mac1).
func TestFrameBudget(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	a, ts := liveApp()
	for i := 0; i < 60; i++ {
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("u%d", i), "user", fmt.Sprintf("Question number %d about something?", i), 2*i)))
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("a%d", i), "assistant", richReply, 2*i+1)))
	}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
	a.handleEvent(ev("message_added", mustMsg("u-new", "user", "Stream please", 120)))
	a.handleEvent(ev("message_added", mustMsg("a-new", "assistant", "", 121)))

	builds := 0
	tt := ui.NewTester(func(c *ui.Context) { builds++; a.View(c) }, 1440, 900)
	tt.Frame()
	tt.Advance(time.Second) // settle the follow-end scroll

	words := strings.SplitAfter(strings.Repeat(richReply+"\n\n", 4), " ")
	const frame = time.Second / 120
	var costs []time.Duration
	seq := 0
	for i, w := range words {
		seq++
		a.handleEvent(ev("message_delta", map[string]any{"messageId": "a-new", "threadId": "t1", "deltas": []map[string]any{
			{"type": "text_append", "seq": seq, "partIndex": 0, "text": w},
		}}))
		start := time.Now()
		tt.Advance(frame)
		if i > 10 { // past warm-up (first layouts, glyph caches)
			costs = append(costs, time.Since(start))
		}
	}
	if !ts.list.FollowEnd {
		t.Error("streaming lost follow-end")
	}
	report(t, "stream", costs, frame)

	// Scroll up through the whole thread, one wheel step per frame. The
	// Tester's Wheel settles the smooth-scroll animation by running up to
	// 20 frames back to back, so a step is several frames: its cost is
	// split evenly over the frames it ran.
	costs = costs[:0]
	for i := 0; i < 400; i++ {
		b0 := builds
		start := time.Now()
		tt.Wheel(900, 450, 0, 60)
		tt.Advance(frame)
		d, n := time.Since(start), max(builds-b0, 1)
		for range n {
			costs = append(costs, d/time.Duration(n))
		}
	}
	report(t, "scroll", costs, frame)
}

func report(t *testing.T, name string, costs []time.Duration, budget time.Duration) {
	t.Helper()
	sort.Slice(costs, func(i, j int) bool { return costs[i] < costs[j] })
	pct := func(p float64) time.Duration { return costs[int(float64(len(costs)-1)*p)] }
	t.Logf("%s: frames=%d p50=%v p95=%v p99=%v max=%v", name, len(costs), pct(.5), pct(.95), pct(.99), costs[len(costs)-1])
	if pct(.95) > budget {
		t.Errorf("%s: p95 frame %v is over the 120 Hz budget %v", name, pct(.95), budget)
	}
}
