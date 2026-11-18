//go:build contract

package contract

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnattemptcompletion): whether a turn offers Gemini's
// AttemptCompletion tool (Go's turns.ServeAttemptCompletion in go mode,
// usesAttemptCompletion in node mode): a "gemini" model id in any case, on
// any provider but acp, without image output. Each leg's first generation
// request is reduced to whether the tool is offered. The golden is recorded
// in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnAttemptCompletion sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnAttemptCompletion sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_ATTEMPT_COMPLETION=1 CT_RUN=TestTurnAttemptCompletion sh server-go/scripts/contract.sh go
func TestTurnAttemptCompletion(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	chat := map[string]any{"apiFormat": "openai-chat"}
	var lines []string
	for _, leg := range []struct {
		label, typ, path, model string
		extra                   map[string]any
		kind                    mockllm.Kind
	}{
		{"google gemini", "google", "/v1beta", "gemini-ct-ac", nil, mockllm.KindGoogle},
		{"custom gemini", "custom", "/v1", "mock-gemini-ct", chat, mockllm.KindChat},
		{"custom GEMINI", "custom", "/v1", "Mock-GEMINI-Up", chat, mockllm.KindChat},
		{"custom claude", "custom", "/v1", "mock-claude-ct", chat, mockllm.KindChat},
		{"openrouter gemini", "openrouter", "/v1", "google/gemini-ct", nil, mockllm.KindChat},
	} {
		model := b6Provider(t, c, leg.typ, llm.URL+leg.path, leg.model, leg.extra)
		tag := uniq("ct-tac")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "finish "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(leg.kind) {
			if r.IsGeneration() && strings.Contains(r.LastUserText(), tag) {
				req = &r
				break
			}
		}
		if req == nil {
			t.Fatalf("%s: no %s generation request", leg.label, leg.kind)
		}
		offered := "no"
		if slices.Contains(req.ToolNames(), "AttemptCompletion") {
			offered = "yes"
		}
		lines = append(lines, leg.label+" AttemptCompletion="+offered)
	}
	goldenCompare(t, "turn-attempt-completion.golden.txt", lines)
}
