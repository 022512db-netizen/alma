package ai

import (
	"context"
	"iter"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

type scriptedStreamModel struct {
	calls int
	steps [][]provider.StreamPart
}

func (m *scriptedStreamModel) Provider() string                                         { return "scripted.chat" }
func (m *scriptedStreamModel) ModelID() string                                          { return "m1" }
func (m *scriptedStreamModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp { return nil }
func (m *scriptedStreamModel) DoGenerate(context.Context, provider.CallOptions) (*provider.GenerateResult, error) {
	return &provider.GenerateResult{FinishReason: provider.FinishReason{Unified: "stop"}}, nil
}
func (m *scriptedStreamModel) DoStream(_ context.Context, _ provider.CallOptions) (*provider.StreamResult, error) {
	idx := m.calls
	m.calls++
	var parts []provider.StreamPart
	if idx < len(m.steps) {
		parts = m.steps[idx]
	}
	seq := iter.Seq[provider.StreamPart](func(yield func(provider.StreamPart) bool) {
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	})
	return &provider.StreamResult{Stream: seq}, nil
}

// Regression: an invalid provider-executed tool call must not emit a client
// tool-error, and StreamText must never launch a next step when any client
// tool-call lacks a matching client result (which immediately fails inside
// ConvertToLanguageModelPrompt with MissingToolResultsError).
func TestStreamTextInvalidProviderExecutedToolCallDoesNotTriggerMissingToolResults(t *testing.T) {
	inTok, outTok := 10, 5
	model := &scriptedStreamModel{
		steps: [][]provider.StreamPart{
			{
				{Type: provider.StreamStreamStart},
				// Invalid provider-executed dynamic call (broken JSON input).
				{
					Type:             provider.StreamToolCall,
					ToolCallID:       "srv_bad",
					ToolName:         "web_search",
					Input:            "{not valid json",
					ProviderExecuted: provider.Bool(true),
					Dynamic:          provider.Bool(true),
				},
				// Client tool call whose tool has no Execute handler (stays unanswered).
				{
					Type:       provider.StreamToolCall,
					ToolCallID: "call_client_unexecuted",
					ToolName:   "client_only",
					Input:      `{"q":"x"}`,
				},
				{
					Type:         provider.StreamFinish,
					FinishReason: &provider.FinishReason{Unified: provider.FinishToolCalls},
					Usage:        &provider.Usage{InputTokens: provider.InputTokens{Total: &inTok}, OutputTokens: provider.OutputTokens{Total: &outTok}},
				},
			},
			// Step 1 should never be reached.
			{
				{Type: provider.StreamStreamStart},
				{Type: provider.StreamTextStart, ID: "t"},
				{Type: provider.StreamTextDelta, ID: "t", Delta: "unexpected"},
				{Type: provider.StreamTextEnd, ID: "t"},
				{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: provider.FinishStop}},
			},
		},
	}

	tools := NewToolSet()
	tools.Add("client_only", &Tool{
		InputSchema: JSONSchema(jsjson.Obj("type", "object", "properties", jsjson.Obj("q", jsjson.Obj("type", "string")))),
		// Intentionally nil Execute: waiting for client results.
	})

	prompt := "test"
	res := StreamText(context.Background(), StreamTextOptions{
		Model:         model,
		PromptOptions: PromptOptions{Prompt: &prompt},
		Tools:         tools,
		StopWhen:      []StopCondition{StepCountIs(3)},
	})

	var sawClientToolError bool
	for p := range res.Stream() {
		if p.Type == "tool-error" && !provider.IsTrue(p.ProviderExecuted) {
			sawClientToolError = true
		}
		if p.Type == "error" {
			t.Fatalf("unexpected stream error: %v", p.Error)
		}
	}
	if err := res.Err(); err != nil {
		t.Fatalf("StreamText failed: %v", err)
	}
	if sawClientToolError {
		t.Fatal("invalid provider-executed tool call emitted a client tool-error")
	}
	if model.calls != 1 {
		t.Fatalf("expected StreamText to stop after 1 step, got %d model calls", model.calls)
	}
}
