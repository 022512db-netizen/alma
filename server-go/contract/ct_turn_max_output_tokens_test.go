//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnmaxout): the output limit a turn sends (Go's
// turns.ServeMaxOutputTokens in go mode, computeTurnMaxOutputTokens in node
// mode): explicit for anthropic, else only with a user override. Each leg's
// generation request is reduced to its output-limit field. The golden is
// recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnMaxOutputTokens sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnMaxOutputTokens sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_MAX_OUTPUT_TOKENS=1 CT_RUN=TestTurnMaxOutputTokens sh server-go/scripts/contract.sh go
func TestTurnMaxOutputTokens(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	override := func(n int) map[string]any {
		return map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "maxOutputTokens": n}}
	}
	var lines []string
	for _, leg := range []struct {
		label, typ  string
		extra, mext map[string]any
		kind        mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, nil, mockllm.KindAnthropic},
		{"anthropic override", "anthropic", nil, override(12345), mockllm.KindAnthropic},
		{"custom-chat", "custom", map[string]any{"apiFormat": "openai-chat"}, nil, mockllm.KindChat},
		{"custom-chat override", "custom", map[string]any{"apiFormat": "openai-chat"}, override(2222), mockllm.KindChat},
		{"custom-anthropic", "custom", map[string]any{"apiFormat": "anthropic"}, nil, mockllm.KindAnthropic},
		{"custom-anthropic override", "custom", map[string]any{"apiFormat": "anthropic"}, override(4321), mockllm.KindAnthropic},
		{"openai override", "openai", nil, override(3333), mockllm.KindResponses},
	} {
		model := b5Provider(t, c, llm, leg.typ, leg.extra, leg.mext)
		tag := uniq("ct-tmaxout")
		llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "limit "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(leg.kind) {
			if r.Stream && strings.Contains(r.LastUserText(), tag) {
				req = &r
				break
			}
		}
		if req == nil {
			t.Fatalf("%s: no %s generation request", leg.label, leg.kind)
		}
		field := "none"
		for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
			if v, ok := req.JSON[k]; ok {
				field = k + "=" + string(mustJSON(v))
			}
		}
		lines = append(lines, leg.label+" "+string(leg.kind)+" "+field)
	}
	goldenCompare(t, "turn-max-output-tokens.golden.txt", lines)
}
