// PR-0 Reproducible Performance Baseline — Desktop Native (Go + MyGo)
//
// ZERO behavior change. Measures current desktop-native hot paths on
// realistic heavy conversation/workspace/UI workloads.
//
// Run:
//   cd desktop-native && go test -run='^$' -bench=BenchmarkBaseline -benchmem ./internal/app/
package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// D1: Streaming message_delta into a 1,000-message thread.
// Measures handleEvent -> onDeltas -> writeLive -> m.Clone -> ledger.Merge (full slice copy)
// -> setMessages -> FindIllegitimatelyLost (2 maps + 2N iteration).
func BenchmarkBaseline_D1_StreamDelta_1000Msgs(b *testing.B) {
	a, _ := liveApp()
	for i := 0; i < 500; i++ {
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("u%d", i), "user", "Question text", 2*i)))
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("a%d", i), "assistant", "Answer text with some details", 2*i+1)))
	}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
	a.handleEvent(ev("message_added", mustMsg("a-live", "assistant", "", 1000)))

	seq := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		seq++
		a.handleEvent(ev("message_delta", map[string]any{
			"messageId": "a-live",
			"threadId":  "t1",
			"deltas": []map[string]any{
				{"type": "text_append", "seq": seq, "partIndex": 0, "text": "word "},
			},
		}))
	}
}

// D2: Per-frame uncached msgInput(pt) json.Unmarshal on realistic Edit/Bash tool parts.
func BenchmarkBaseline_D2_MsgInput_PerFrame_20Tools(b *testing.B) {
	parts := make([]api.Part, 20)
	for i := range parts {
		raw, _ := json.Marshal(map[string]any{
			"file_path":  fmt.Sprintf("/Users/me/workspace/projects/alma/desktop-native/internal/app/file_%d.go", i),
			"old_string": strings.Repeat("func oldLine() { return }\n", 30),
			"new_string": strings.Repeat("func newLine() { return }\n", 35),
		})
		parts[i] = api.Part{Type: "tool-Edit", ToolCallID: fmt.Sprintf("tc-%d", i), Input: raw}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for i := range parts {
			m := msgInput(&parts[i])
			if len(m) == 0 {
				b.Fatal("empty")
			}
		}
	}
}

// D3: Per-frame uncached igParse(code) infographic DSL parsing.
func BenchmarkBaseline_D3_IgParse_PerFrame(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("infographic chart-column-simple\ndata\n  title Quarterly Metrics\n  desc Revenue and growth across regions\n  items\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&sb, "    - label Region %d\n      desc Quarterly performance summary for region %d\n      value %d\n", i, i, (i+1)*125)
	}
	src := sb.String()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		doc, perr := igParse(src)
		if perr != "" || len(doc.items) == 0 {
			b.Fatalf("igParse failed: %s", perr)
		}
	}
}

// D4: Streaming x1ArtWhole on a 15 KB assistant reply with code fences (cache misses every delta).
func BenchmarkBaseline_D4_X1ArtWhole_Streaming_15KB(b *testing.B) {
	a, _ := liveApp()
	base := "Here is an explanation.\n\n```go\n" + strings.Repeat("func compute(x int) int { return x * 2 }\n", 300) + "```\n\nMore prose "
	m := api.Message{
		ID:       "m-art-stream",
		ThreadID: "t1",
		Message: api.UIMessage{
			ID:   "m-art-stream",
			Role: "assistant",
			Parts: []api.Part{
				{Type: "text", Text: base, State: "streaming"},
			},
		},
	}
	i := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		i++
		// Simulate each delta appending a token -> busts e.full != full cache.
		m.Message.Parts[0].Text = base + fmt.Sprintf("tok%d", i)
		_, _, _, _, _ = a.x1ArtWhole(&m, 0, true)
	}
}

// D5: sbProjBuild on 5,000 threads across 80 workspaces when switching active chat (a.current changes).
func BenchmarkBaseline_D5_SbProjBuild_5000Threads(b *testing.B) {
	a, _ := liveApp()
	a.sbInit()
	ws := make([]api.Workspace, 80)
	for i := range ws {
		ws[i] = api.Workspace{ID: fmt.Sprintf("ws-%02d", i), Name: fmt.Sprintf("Project %02d", i), Path: fmt.Sprintf("/work/p%02d", i)}
	}
	a.sb.workspaces = ws
	a.sb.wsAsked = true
	now := time.Now().UTC()
	threads := make([]api.Thread, 5000)
	for i := range threads {
		wsID := ws[i%len(ws)].ID
		threads[i] = api.Thread{
			ID:          fmt.Sprintf("th-%04d", i),
			Title:       fmt.Sprintf("Conversation %04d", i),
			WorkspaceID: &wsID,
			UpdatedAt:   now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339),
		}
	}
	a.threads = threads
	a.sbTouch()
	a.sbProjBuild() // warm once

	k := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		k++
		a.current = threads[k%len(threads)].ID
		a.sbProjBuild()
	}
}

// D6: Non-virtualized Team chat frame cost with 300 messages (ui.Scroll + ui.Column).
func BenchmarkBaseline_D6_TeamChatFrame_300Rows(b *testing.B) {
	a, _ := liveApp()
	st := a.cvTeam()
	st.status = &api.TeamStatus{Mode: "host"}
	st.channels = []api.CVTeamChannel{{Name: "general", ThreadID: "team-t1"}}
	st.selected = "team-t1"
	st.shown = "team-t1"
	st.msgs = make([]api.CVTeamMessage, 300)
	st.rows = make([]cvTeamRow, 300)
	for i := range st.rows {
		id := fmt.Sprintf("tm-%d", i)
		txt := fmt.Sprintf("Message %d discussing rollout latency, cache invalidation and streaming frame budget.", i)
		st.msgs[i] = api.CVTeamMessage{ID: id, ThreadID: "team-t1", Role: "user", Parts: []api.Part{{Type: "text", Text: txt}}}
		st.rows[i] = cvTeamRow{
			id:   id,
			slot: id,
			head: i%4 == 0,
			name: "teammate",
			time: "10:00",
			text: txt,
			msg:  &st.msgs[i],
		}
	}
	p := paletteDark
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		a.cvTeamMessages(c, p, st)
	}, 1200, 800)
	tt.Frame() // warm glyph caches
	if builds == 0 || !tt.HasText("Message 299") {
		b.Fatalf("D6 did not render bottom rows (builds=%d)", builds)
	}

	k := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		k++
		b0 := builds
		// Mouse move triggers a real immediate-mode frame rebuild + layout + paint of all 300 rows.
		tt.Move(float32(300+(k%200)), float32(200+(k%200)))
		if builds == b0 {
			tt.Frame()
		}
		if builds == b0 {
			b.Fatal("frame did not rebuild")
		}
	}
}
