package hermes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

func splitRun(parts []provider.StreamPart) string {
	tools := []Tool{{Name: "Bash", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}, "required": []any{"command"}}}}
	src := func(yield func(provider.StreamPart) bool) {
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	}
	var b strings.Builder
	for p := range transformStream(stitchSplitToolCalls(src), tools, nil) {
		switch p.Type {
		case provider.StreamTextDelta:
			fmt.Fprintf(&b, "T[%s]", p.Delta)
		case provider.StreamReasoningDelta:
			fmt.Fprintf(&b, "R[%s]", p.Delta)
		case provider.StreamReasoningEnd:
			b.WriteString("RE ")
		case provider.StreamToolCall:
			fmt.Fprintf(&b, "CALL[%s %s]", p.ToolName, p.Input)
		}
	}
	return b.String()
}

func splitParts(reason, text []string) []provider.StreamPart {
	ps := []provider.StreamPart{{Type: provider.StreamStreamStart}}
	if len(reason) > 0 {
		ps = append(ps, provider.StreamPart{Type: provider.StreamReasoningStart, ID: "r"})
		for _, r := range reason {
			ps = append(ps, provider.StreamPart{Type: provider.StreamReasoningDelta, ID: "r", Delta: r})
		}
		ps = append(ps, provider.StreamPart{Type: provider.StreamReasoningEnd, ID: "r"})
	}
	if len(text) > 0 {
		ps = append(ps, provider.StreamPart{Type: provider.StreamTextStart, ID: "t"})
		for _, x := range text {
			ps = append(ps, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: x})
		}
		ps = append(ps, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"})
	}
	return append(ps, provider.StreamPart{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: "stop"}})
}

// TestSplitToolCallAcrossReasoning: a <tool_call> opened in the thinking and
// closed in the answer runs, instead of a bare </tool_call> in the reply
// (Discord: WuSix).
func TestSplitToolCallAcrossReasoning(t *testing.T) {
	call := `{"name":"Bash","arguments":{"command":"ls -la"}}`
	cases := []struct {
		name  string
		parts []provider.StreamPart
		want  string
	}{
		{"whole call in thinking, close in answer",
			splitParts([]string{"let me look.\n<tool_", "call>" + call}, []string{"</tool_call>"}),
			`R[let me look.
]RE CALL[Bash {"command":"ls -la"}]`},
		{"half the JSON in thinking",
			splitParts([]string{"let me look.\n<tool_call>", `{"name":"Bash",`}, []string{`"arguments":{"command":"ls -la"}}`, "</tool_", "call>"}),
			`R[let me look.
]RE CALL[Bash {"command":"ls -la"}]`},
		{"open tag only in thinking",
			splitParts([]string{"ok <tool_call>"}, []string{call + "</tool_call>"}),
			`R[ok ]RE CALL[Bash {"command":"ls -la"}]`},
		{"call closed inside thinking stays thinking",
			splitParts([]string{"plan: <tool_call>" + call + "</tool_call> then"}, []string{"Done."}),
			`R[plan: <tool_call>` + call + `</tool_call> then]RE T[Done.]`},
		{"tag mentioned in thinking, answer never closes it",
			splitParts([]string{"the format is <tool_call>"}, []string{"Here is the answer."}),
			`R[the format is ]R[<tool_call>]RE T[Here is the answer.]`},
		{"partial tag at the end of thinking",
			splitParts([]string{"hmm <tool"}, []string{"Hi"}),
			`R[hmm ]R[<tool]RE T[Hi]`},
		{"no thinking",
			splitParts(nil, []string{"Let me check.\n<tool_call>", call, "</tool_call>"}),
			`T[Let me check.
]CALL[Bash {"command":"ls -la"}]`},
	}
	for _, c := range cases {
		if got := splitRun(c.parts); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
