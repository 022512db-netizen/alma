//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtCacheControlFallbackTurn: a custom (OpenAI Chat) provider's turn
// carries the prompt-cache marker (applyCaching:
// PROMPT_CACHE_PROVIDER_OPTIONS.openaiCompatible), and the provider's fetch
// is wrapped by wrapFetchWithCacheControlFallback (cacheControlFallback.ts):
//   - refused: a 4xx whose body names cache_control is answered by the same
//     request without it, and that endpoint and model get none from then on
//     (a second turn sends one request, unmarked);
//   - a 4xx that does not name it is the turn's error, sent once;
//   - an endpoint that takes it keeps getting it.
//
// Each leg has its own mock server, so the refusals (kept per URL and
// model for the server's life) do not reach the others or another run.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtCacheControlFallbackTurn sh scripts/contract.sh node
//	CT_RUN=TestCtCacheControlFallbackTurn sh scripts/contract.sh go
func TestCtCacheControlFallbackTurn(t *testing.T) {
	c := newClient(t)
	var lines []string
	const marker = `,"cache_control":{"type":"ephemeral"}`
	legs := []struct {
		label  string
		refuse *mockllm.Reply
		turns  int
	}{
		{"refused", &mockllm.Reply{Status: 422, ErrorBody: `{"detail":[{"type":"extra_forbidden","loc":["body","messages",0,"system","cache_control"],"msg":"Extra inputs are not permitted","input":{"type":"ephemeral"}}]}`}, 2},
		{"refused, upper case", &mockllm.Reply{Status: 400, ErrorBody: `{"error":{"message":"Unknown field: messages[1].content[0].CACHE_CONTROL"}}`}, 2},
		{"4xx not naming it", &mockllm.Reply{Status: 422, ErrorBody: `{"error":{"message":"Extra inputs are not permitted"}}`}, 1},
		{"taken", nil, 2},
	}
	for _, leg := range legs {
		llm := ctLLM(t)
		model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		for turn := 1; turn <= leg.turns; turn++ {
			label := fmt.Sprintf("%s turn %d", leg.label, turn)
			tag := "ct-cache-control [" + label + "]"
			ours := func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }
			if leg.refuse != nil {
				llm.On(func(r *mockllm.Request) bool { return ours(r) && bytes.Contains(r.Body, []byte("cache_control")) }, *leg.refuse)
			}
			llm.On(ours, mockllm.Reply{Text: "ok " + label})
			evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
			if i := indexOf(evs, 0, isType("generation_error")); i >= 0 {
				lines = append(lines, label+" generation_error error="+strings.ReplaceAll(string(mustJSON(dig(evs[i], "data", "error"))), llm.URL, "<LLM>"))
			} else if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s: turn did not end; types %v", label, evTypes(evs))
			}
			var sent []mockllm.Request
			for _, r := range llm.RequestsOf(mockllm.KindChat) {
				if ours(&r) {
					sent = append(sent, r)
				}
			}
			var counts []int
			for _, r := range sent {
				counts = append(counts, bytes.Count(r.Body, []byte("cache_control")))
			}
			lines = append(lines, fmt.Sprintf("%s requests=%d cache_control=%v", label, len(sent), counts))
			if len(sent) == 2 {
				want := strings.ReplaceAll(string(sent[0].Body), marker, "")
				lines = append(lines, fmt.Sprintf("%s retry is the request without the marker: %v", label, string(sent[1].Body) == want))
			}
			lines = append(lines, label+" text="+string(mustJSON(lastAssistantText(t, c, tid))))
		}
	}
	goldenCompare(t, "cache-control-turn.golden.txt", lines)
}
