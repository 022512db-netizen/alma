//go:build contract

package contract

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B101: OpenCode Go turns (createOpenCodeGoLanguageModel; Go:
// internal/turns/opencodego.go). Each model family goes over its own
// protocol, every request carries the thread's x-opencode-session and the
// Alma user agent, and a tool turn replays its result. The go modes stream
// these turns in Go.
func TestB101OpenCodeGoTurn(t *testing.T) {
	c := newClient(t)
	for _, tc := range []struct {
		model, apiFormat, path string
		kind                   mockllm.Kind
	}{
		{"kimi-k2", "", "/v1/chat/completions", mockllm.KindChat},
		{"qwen3-coder", "", "/v1/messages", mockllm.KindAnthropic},
		{"claude-x", "openai-chat", "/v1/messages", mockllm.KindAnthropic},
		{"gpt-5", "", "/v1/responses", mockllm.KindResponses},
		{"gemini-3-pro", "", "/v1/models/gemini-3-pro:streamGenerateContent", mockllm.KindGoogle},
	} {
		t.Run(tc.model, func(t *testing.T) {
			llm := ctLLM(t)
			id := uniq("ct-b101-ocg")
			c.post("/api/providers", map[string]any{
				"id": id, "name": "CT B101 opencode-go", "type": "opencode-go", "apiKey": "ct-key", "baseURL": llm.URL + "/v1/",
				"enabled": true, "models": []string{tc.model},
			}).Want(201)
			t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
			entry := map[string]any{"id": tc.model, "capabilityOverrides": map[string]any{"functionCalling": true}}
			if tc.apiFormat != "" {
				entry["apiFormat"] = tc.apiFormat
			}
			c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{tc.model}, "availableModels": []any{entry}}).Want(200)

			first, second, follow := b5ToolTurnRaw(t, c, llm, id+":"+tc.model, tc.kind, "ct-b101-"+tc.model)
			sid := first.Header.Get("X-Opencode-Session")
			if sid == "" {
				t.Fatalf("no session header: %v", first.Header)
			}
			for i, r := range []mockllm.Request{first, second, follow} {
				if r.Path != tc.path {
					t.Fatalf("request %d path %s, want %s", i, r.Path, tc.path)
				}
				if got := r.Header.Get("X-Opencode-Session"); got != sid {
					t.Fatalf("request %d session %q, want %q", i, got, sid)
				}
				if ua := r.Header.Get("User-Agent"); ua != "Alma-Desktop/1.0" {
					t.Fatalf("request %d user agent %q", i, ua)
				}
			}
		})
	}
}
