package turns

import (
	"context"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// dsmlTextModel streams DeepSeek's DSML markup as plain text, as a router in
// front of it does now and then, and records the tools it was sent.
type dsmlTextModel struct {
	text      string
	sawTools  int
	sawPrompt provider.Prompt
}

func (m *dsmlTextModel) Provider() string { return "test.chat" }
func (m *dsmlTextModel) ModelID() string  { return "group/deepseek" }
func (m *dsmlTextModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return nil
}
func (m *dsmlTextModel) DoGenerate(context.Context, provider.CallOptions) (*provider.GenerateResult, error) {
	return nil, nil
}
func (m *dsmlTextModel) DoStream(_ context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	m.sawTools = len(opts.Tools)
	m.sawPrompt = opts.Prompt
	text := m.text
	return &provider.StreamResult{Stream: func(yield func(provider.StreamPart) bool) {
		parts := []provider.StreamPart{{Type: provider.StreamStreamStart}, {Type: provider.StreamTextStart, ID: "t"}}
		for _, d := range chunked(text, 3) {
			parts = append(parts, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: d})
		}
		parts = append(parts, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"},
			provider.StreamPart{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: "stop"}})
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	}}, nil
}

// A model on the hermes path (no native function calling known) is sent no
// tools; the DSML it writes must still become the call (Discord: WuSix).
func TestDSMLRecoveredUnderHermes(t *testing.T) {
	for _, hermesOn := range []bool{false, true} {
		inner := &dsmlTextModel{text: "我先看一下。\n" + dsmlTwoCalls}
		m := withHermesDSML(inner, hermesOn)
		res, err := m.DoStream(context.Background(), provider.CallOptions{
			Prompt: provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "which herdr"}}}},
			Tools: []provider.Tool{{Type: "function", Name: "Bash", InputSchema: map[string]any{
				"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}},
			}}},
		})
		if err != nil {
			t.Fatalf("hermes=%v: %v", hermesOn, err)
		}
		var parts []provider.StreamPart
		for p := range res.Stream {
			parts = append(parts, p)
		}
		text, calls, finish := summarize(parts)
		if hermesOn && inner.sawTools != 0 {
			t.Fatalf("hermes sent the model %d tools; this test needs the hermes shape", inner.sawTools)
		}
		if len(calls) != 2 || calls[0].ToolName != "Bash" || finish != "tool-calls" {
			t.Fatalf("hermes=%v: calls %+v finish %q text %q", hermesOn, calls, finish, text)
		}
		if text != "我先看一下。\n" {
			t.Fatalf("hermes=%v: text %q", hermesOn, text)
		}
	}
}
