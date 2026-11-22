package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

func countToolOutputSets(deltas [][]byte) (n, bytes int) {
	for _, d := range deltas {
		if strings.Contains(string(d), `"type":"tool_output_set"`) {
			n++
			bytes += len(d)
		}
	}
	return n, bytes
}

// A tool output already sent is not sent again with every streamed chunk:
// every Go snapshot is a deep copy (ReadUIMessageStream), and a fresh output
// identity per copy re-broadcast a read-back image with each text delta —
// ~60 MB/s through Node and back to every client (Discord: tangcuyu, xuetom).
func TestTrackerToolOutputSentOnce(t *testing.T) {
	image := strings.Repeat("A", 2<<20)
	live := ai.UIMessage{ID: "m", Role: "assistant", Parts: []ai.UIMessagePart{
		{Type: "tool-Read", ToolCallID: "c1", State: "input-available", Input: jsjson.Obj("file_path", "/tmp/cat.png")},
	}}
	tr := &tracker{}
	tr.init(nil)
	var all [][]byte
	step := func() {
		snap := live.Clone()
		for _, d := range tr.deltas("m", "t", snap.Parts) {
			all = append(all, d)
		}
	}
	step()
	live.Parts[0].State = "output-available"
	live.Parts[0].Output = jsjson.Obj("type", "image", "is_image", true, "image_base64", image, "size", 123.0)
	step()
	live.Parts = append(live.Parts, ai.UIMessagePart{Type: "text", Text: "", State: "streaming"})
	for i := 0; i < 200; i++ {
		live.Parts[1].Text += "word "
		step()
	}
	n, bytes := countToolOutputSets(all)
	if n != 1 {
		t.Fatalf("tool_output_set sent %d times (%d bytes), want once", n, bytes)
	}

	// A new output is still sent, even one of the same size.
	live.Parts[0].Output = jsjson.Obj("type", "image", "is_image", true, "image_base64", strings.Repeat("B", 2<<20), "size", 123.0)
	all = nil
	step()
	if n, _ := countToolOutputSets(all); n != 1 {
		t.Fatalf("a replaced output: tool_output_set sent %d times, want 1", n)
	}
	// So is an edit inside it.
	live.Parts[0].Output.(*jsjson.Object).Set("size", 124.0)
	all = nil
	step()
	if n, _ := countToolOutputSets(all); n != 1 {
		t.Fatalf("an edited output: tool_output_set sent %d times, want 1", n)
	}
	// And a state change with the same output.
	live.Parts[0].State = "output-error"
	all = nil
	step()
	if n, _ := countToolOutputSets(all); n != 1 {
		t.Fatalf("a state change: tool_output_set sent %d times, want 1", n)
	}
}

// Outputs of every shape a tool returns keep one identity across copies.
func TestTrackerOutputIdentityStableAcrossClones(t *testing.T) {
	outputs := []any{
		"plain text output",
		jsjson.Obj("stdout", "ok", "exitCode", 0.0, "nested", []any{1.0, "x", jsjson.Obj("k", true)}),
		map[string]any{"a": "b", "c": []any{"d"}},
		[]any{jsjson.Obj("type", "text", "text", "hi")},
	}
	for i, out := range outputs {
		tr := &tracker{}
		p := ai.UIMessagePart{Type: "tool-X", Output: out}
		a := tr.outputID(p.Clone().Output)
		b := tr.outputID(p.Clone().Output)
		if a == 0 || a != b {
			t.Fatalf("output %d: identity %d then %d, want one non-zero identity", i, a, b)
		}
	}
	if id := (&tracker{}).outputID(nil); id != 0 {
		t.Fatalf("no output: identity %d, want 0", id)
	}
}
