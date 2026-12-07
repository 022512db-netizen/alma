package providerutils

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

func TestStreamingToolCallTrackerSynthesizesMissingOrEmptyID(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	idx0 := 0
	idx1 := 1
	seq := 0
	var parts []provider.StreamPart
	tr := &StreamingToolCallTracker{
		Emit: func(p provider.StreamPart) { parts = append(parts, p) },
		GenerateID: func() string {
			seq++
			if seq == 1 {
				return "gen_1"
			}
			return "gen_2"
		},
	}

	// Missing id (nil) — common on Ollama / local vLLM Qwen builds.
	if err := tr.ProcessDelta(ToolCallDelta{
		Index:    &idx0,
		Function: &ToolCallDeltaFunction{Name: strPtr("Bash"), Arguments: strPtr(`{"command":`)},
	}); err != nil {
		t.Fatalf("nil id failed: %v", err)
	}
	if err := tr.ProcessDelta(ToolCallDelta{
		Index:    &idx0,
		Function: &ToolCallDeltaFunction{Arguments: strPtr(`"ls"}`)},
	}); err != nil {
		t.Fatalf("arg delta failed: %v", err)
	}
	// Empty string id ("") — seen on some DashScope/Qwen proxies.
	if err := tr.ProcessDelta(ToolCallDelta{
		Index:    &idx1,
		ID:       strPtr(""),
		Function: &ToolCallDeltaFunction{Name: strPtr("Read"), Arguments: strPtr(`{"file_path":"a.ts"}`)},
	}); err != nil {
		t.Fatalf("empty id failed: %v", err)
	}
	tr.Flush()

	var calls []provider.StreamPart
	for _, p := range parts {
		if p.Type == provider.StreamToolCall {
			calls = append(calls, p)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("got %d calls, want 2: %+v", len(calls), parts)
	}
	if calls[0].ToolCallID != "gen_1" || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"ls"}` {
		t.Fatalf("call 0 = %+v", calls[0])
	}
	if calls[1].ToolCallID != "gen_2" || calls[1].ToolName != "Read" || calls[1].Input != `{"file_path":"a.ts"}` {
		t.Fatalf("call 1 = %+v", calls[1])
	}
}
