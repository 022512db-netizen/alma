package turns

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// trackerTurn is a long agentic reply: tools finished tool parts (a file
// write, a shell command with a non-string option, an edit list), then the
// text part a chunk is streaming into.
func trackerTurn(tools int) ai.UIMessage {
	m := ai.UIMessage{ID: "m", Role: "assistant"}
	body := strings.Repeat("func f() { return 42 } // héllo wörld\n", 250) // ~10 KB
	for i := 0; i < tools; i++ {
		var p ai.UIMessagePart
		switch i % 3 {
		case 0:
			p = ai.UIMessagePart{Type: "tool-Write", Input: jsjson.Obj("file_path", fmt.Sprintf("/src/f%d.go", i), "content", body)}
		case 1:
			p = ai.UIMessagePart{Type: "tool-Bash", Input: jsjson.Obj("command", "go test ./...", "timeout", float64(120000), "env", jsjson.Obj("CGO_ENABLED", "0"))}
		default:
			edits := []any{}
			for j := 0; j < 8; j++ {
				edits = append(edits, jsjson.Obj("old_string", body[:300], "new_string", body[300:700]))
			}
			p = ai.UIMessagePart{Type: "tool-MultiEdit", Input: jsjson.Obj("file_path", "/src/x.go", "edits", edits)}
		}
		p.ToolCallID = fmt.Sprintf("call_%d", i)
		p.State = "output-available"
		p.Output = strings.Repeat("ok\n", 300)
		m.Parts = append(m.Parts, p)
	}
	m.Parts = append(m.Parts, ai.UIMessagePart{Type: "text", Text: "", State: "streaming"})
	return m
}

// BenchmarkTrackerChunk is one streamed text chunk of a long reply: the
// snapshot copy ReadUIMessageStream yields, diffed into its deltas.
func BenchmarkTrackerChunk(b *testing.B) {
	for _, tools := range []int{0, 30, 300} {
		b.Run(fmt.Sprintf("tools=%d", tools), func(b *testing.B) {
			live := trackerTurn(tools)
			tr := &tracker{epoch: "e"}
			tr.init(live.Clone().Parts)
			last := &live.Parts[len(live.Parts)-1]
			b.ReportAllocs()
			for b.Loop() {
				last.Text += "word "
				if len(last.Text) > 64<<10 {
					last.Text = ""
					tr.init(live.Clone().Parts)
				}
				snap := live.Clone()
				if d := tr.deltas("m", "t", snap.Parts); len(d) == 0 {
					b.Fatal("no delta")
				}
			}
		})
	}
}

// BenchmarkTrackerToolInputChunk is one chunk of a tool input streaming in
// (a file being written): content grows by a line a chunk, to 48 KB.
func BenchmarkTrackerToolInputChunk(b *testing.B) {
	live := ai.UIMessage{ID: "m", Role: "assistant", Parts: []ai.UIMessagePart{{Type: "tool-Write", ToolCallID: "c", State: "input-streaming"}}}
	tr := &tracker{epoch: "e"}
	content := ""
	reset := func() {
		content = ""
		live.Parts[0].Input = jsjson.Obj("file_path", "/src/a.go", "content", content)
		tr.init(live.Clone().Parts)
	}
	reset()
	b.ReportAllocs()
	for b.Loop() {
		content += "\tx := compute(y) // ünïcode\n"
		if len(content) > 48<<10 {
			reset()
			content = "\n"
		}
		live.Parts[0].Input = jsjson.Obj("file_path", "/src/a.go", "content", content)
		snap := live.Clone()
		if d := tr.deltas("m", "t", snap.Parts); len(d) == 0 {
			b.Fatal("no delta")
		}
	}
}
