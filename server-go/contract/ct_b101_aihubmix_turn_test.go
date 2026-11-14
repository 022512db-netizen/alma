//go:build contract

package contract

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B101: AIHubMix turns (getAIModel's 'aihubmix' case; Go:
// internal/turns/aihubmix.go). Chat Completions by default, the Responses
// API for a model AIHubMix's catalog lists with a responses endpoint; every
// request carries APP-Code, and Claude 3.7 the 128K-output beta. The
// catalog comes from the suite's mock (ALMA_TEST_AUTH_BASE). The go modes
// stream these turns in Go.
func TestB101AihubmixTurn(t *testing.T) {
	c := newClient(t)
	auth := ctAuthServer(t)
	auth.json("GET", "/api.inferera.com/api/v1/models", 200, map[string]any{"data": []any{
		map[string]any{"model_id": "ct-gpt-r", "endpoints": "responses,chat_completions", "features": "tools"},
		map[string]any{"model_id": "claude-3-7-sonnet", "endpoints": []string{"chat_completions"}, "features": "tools"},
	}})
	for _, tc := range []struct {
		model, path, beta string
		kind              mockllm.Kind
	}{
		{"claude-3-7-sonnet", "/v1/chat/completions", "output-128k-2025-02-19", mockllm.KindChat},
		{"ct-plain", "/v1/chat/completions", "", mockllm.KindChat},
		{"ct-gpt-r", "/v1/responses", "", mockllm.KindResponses},
	} {
		t.Run(tc.model, func(t *testing.T) {
			llm := ctLLM(t)
			id := uniq("ct-b101-ahm")
			c.post("/api/providers", map[string]any{
				"id": id, "name": "CT B101 aihubmix", "type": "aihubmix", "apiKey": "ct-key", "baseURL": llm.URL + "/v1/",
				"enabled": true, "models": []string{tc.model},
			}).Want(201)
			t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
			entry := map[string]any{"id": tc.model, "capabilityOverrides": map[string]any{"functionCalling": true}}
			c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{tc.model}, "availableModels": []any{entry}}).Want(200)

			first, second, follow := b5ToolTurnRaw(t, c, llm, id+":"+tc.model, tc.kind, "ct-b101-"+tc.model)
			for i, r := range []mockllm.Request{first, second, follow} {
				if r.Path != tc.path {
					t.Fatalf("request %d path %s, want %s", i, r.Path, tc.path)
				}
				if r.Header.Get("App-Code") != "OJQA1051" || r.Header.Get("Authorization") != "Bearer ct-key" {
					t.Fatalf("request %d headers %v", i, r.Header)
				}
				if got := r.Header.Get("Anthropic-Beta"); got != tc.beta {
					t.Fatalf("request %d anthropic-beta %q, want %q", i, got, tc.beta)
				}
			}
		})
	}
}
