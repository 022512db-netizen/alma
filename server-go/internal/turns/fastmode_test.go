package turns

import (
	"context"
	"database/sql"
	"iter"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fastStepCaptureModel struct {
	headers []map[string]string
	onCall  func(step int)
}

func (m *fastStepCaptureModel) SpecificationVersion() string                    { return "v3" }
func (m *fastStepCaptureModel) Provider() string                                { return "openai" }
func (m *fastStepCaptureModel) ModelID() string                                 { return "gpt-5.4" }
func (m *fastStepCaptureModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp { return nil }
func (m *fastStepCaptureModel) DoGenerate(context.Context, provider.CallOptions) (*provider.GenerateResult, error) {
	return nil, nil
}

func (m *fastStepCaptureModel) DoStream(_ context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	step := len(m.headers)
	cp := make(map[string]string, len(opts.Headers))
	for k, v := range opts.Headers {
		cp[k] = v
	}
	m.headers = append(m.headers, cp)
	if m.onCall != nil {
		m.onCall(step)
	}
	var seq iter.Seq[provider.StreamPart] = func(yield func(provider.StreamPart) bool) {
		if step == 0 {
			if !yield(provider.StreamPart{Type: "tool-call", ToolCallID: "tc1", ToolName: "echo", Input: `{"x":"1"}`}) {
				return
			}
			yield(provider.StreamPart{Type: "finish", FinishReason: &provider.FinishReason{Unified: "tool-calls"}})
			return
		}
		if !yield(provider.StreamPart{Type: "text-start", ID: "t1"}) {
			return
		}
		if !yield(provider.StreamPart{Type: "text-delta", ID: "t1", Delta: "done"}) {
			return
		}
		if !yield(provider.StreamPart{Type: "text-end", ID: "t1"}) {
			return
		}
		yield(provider.StreamPart{Type: "finish", FinishReason: &provider.FinishReason{Unified: "stop"}})
	}
	return &provider.StreamResult{Stream: seq}, nil
}

// Toggling Fast off mid-turn takes effect on the very next step without
// aborting and re-sending (Discord: tangcuyu).
func TestMidTurnFastModeToggleAppliesOnNextStep(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, fast_mode INTEGER);`)
	if _, err := db.Exec(`INSERT INTO chat_threads (id, fast_mode) VALUES ('th-fast', 1)`); err != nil {
		t.Fatal(err)
	}
	r := &Runner{DB: func() *sql.DB { return db }}
	p := &nodebridge.TurnPrepareResponse{
		ThreadID:          "th-fast",
		ModelServiceTiers: []string{"priority"},
		RequestHeaders:    map[string]string{"x-alma-service-tier": "priority"},
	}
	tr := &turn{r: r, p: p}
	baseHeaders := turnHeaders(p)
	initialVal, initialSet := tr.threadFastNow()
	if !initialSet || !initialVal {
		t.Fatalf("initial fast = (%v, %v), want (true, true)", initialVal, initialSet)
	}

	model := &fastStepCaptureModel{}
	tools := ai.NewToolSet("echo", &ai.Tool{
		Description: "echo",
		InputSchema: ai.MustJSONSchema(`{"type":"object","properties":{"x":{"type":"string"}}}`),
		Execute: func(_ any, _ ai.ToolExecutionOptions) (any, error) {
			// User cancels Fast mode while the tool is running (no abort).
			if _, err := db.Exec(`UPDATE chat_threads SET fast_mode = 0 WHERE id = 'th-fast'`); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	res := ai.StreamText(context.Background(), ai.StreamTextOptions{
		Model:         model,
		PromptOptions: ai.PromptOptions{Messages: []ai.ModelMessage{{Role: "user", Content: "hi"}}},
		Tools:         tools,
		Headers:       baseHeaders,
		StopWhen:      []ai.StopCondition{ai.StepCountIs(4)},
		PrepareStep: func(ai.PrepareStepOptions) (*ai.PrepareStepResult, error) {
			if h := tr.stepFastHeaders(baseHeaders, true, initialVal, initialSet); h != nil {
				return &ai.PrepareStepResult{Headers: h}, nil
			}
			return nil, nil
		},
	})
	for range res.FullStream() {
	}

	if len(model.headers) != 2 {
		t.Fatalf("got %d steps, want 2", len(model.headers))
	}
	if got := model.headers[0]["x-alma-service-tier"]; got != "priority" {
		t.Fatalf("step 0 x-alma-service-tier = %q, want priority", got)
	}
	if got := model.headers[1]["x-alma-service-tier"]; got != "default" {
		t.Fatalf("step 1 x-alma-service-tier = %q, want default after cancelling fast mode", got)
	}
	if got := model.headers[1]["x-session-id"]; got != "th-fast" {
		t.Fatalf("step 1 lost x-session-id: %q", got)
	}
}

func TestStepFastHeadersTransitions(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, fast_mode INTEGER);`)
	if _, err := db.Exec(`INSERT INTO chat_threads (id, fast_mode) VALUES ('th1', NULL)`); err != nil {
		t.Fatal(err)
	}
	tr := &turn{r: &Runner{DB: func() *sql.DB { return db }}, p: &nodebridge.TurnPrepareResponse{ThreadID: "th1"}}
	base := map[string]string{"x-session-id": "th1"}
	initVal, initSet := tr.threadFastNow()
	if initSet {
		t.Fatal("expected unset initial fast_mode")
	}
	// Still unset -> no override.
	if h := tr.stepFastHeaders(base, true, initVal, initSet); h != nil {
		t.Fatalf("unset: got %v, want nil", h)
	}
	// Toggled ON from NULL -> priority.
	_, _ = db.Exec(`UPDATE chat_threads SET fast_mode = 1 WHERE id = 'th1'`)
	if h := tr.stepFastHeaders(base, true, initVal, initSet); h["x-alma-service-tier"] != "priority" {
		t.Fatalf("NULL->ON: got %v", h)
	}
	// Toggled OFF from NULL -> default.
	_, _ = db.Exec(`UPDATE chat_threads SET fast_mode = 0 WHERE id = 'th1'`)
	if h := tr.stepFastHeaders(base, true, initVal, initSet); h["x-alma-service-tier"] != "default" {
		t.Fatalf("NULL->OFF: got %v", h)
	}
	// Model without priority tier -> never adds header.
	if h := tr.stepFastHeaders(base, false, initVal, initSet); h != nil {
		t.Fatalf("unsupported model: got %v, want nil", h)
	}
}
