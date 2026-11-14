//go:build contract

package contract

import (
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B102: copilot turns (getAIModel's 'copilot' case; Go:
// internal/turns/copilotmodel.go over ai/copilot). Copilot's API is the
// suite's auth mock (ALMA_TEST_AUTH_BASE): the token exchange answers there
// and /api.githubcopilot.com/{chat/completions,responses} go to mockllm.
// Every request carries the exchanged token and createCopilotFetch's
// headers; x-initiator is agent only when the last message is not the
// user's. GPT-5 and later (not gpt-5-mini) go over Responses.
func TestB102CopilotTurn(t *testing.T) {
	c := newClient(t)
	auth := ctAuthServer(t)
	llm := ctLLM(t)
	target, _ := url.Parse(llm.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	auth.on("GET", "/api.github.com/copilot_internal/v2/token", func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") != "token gho_ct_turn" {
			ctAuthWrite(w, 401, map[string]any{"message": "Bad credentials"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"token": "cop-turn", "expires_at": time.Now().Add(time.Hour).Unix(), "refresh_in": 1500})
	})
	for _, p := range []string{"/api.githubcopilot.com/chat/completions", "/api.githubcopilot.com/responses"} {
		auth.on("POST", p, func(w http.ResponseWriter, r *http.Request, body string) {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/v1" + strings.TrimPrefix(r.URL.Path, "/api.githubcopilot.com")
			r2.Body = io.NopCloser(strings.NewReader(body))
			r2.ContentLength = int64(len(body))
			proxy.ServeHTTP(w, r2)
		})
	}

	t.Cleanup(func() { c.del("/api/copilot/accounts/ct-gh-turn") })
	c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct_turn", "username": "ct-gh-turn"}).Want(200)

	for _, tc := range []struct {
		model string
		kind  mockllm.Kind
		beta  string
	}{
		{"gpt-4o", mockllm.KindChat, ""},
		{"claude-sonnet-4.5", mockllm.KindChat, "interleaved-thinking-2025-05-14"},
		{"gpt-5.2", mockllm.KindResponses, ""},
	} {
		t.Run(tc.model, func(t *testing.T) {
			id := uniq("ct-b102-copilot")
			c.post("/api/providers", map[string]any{
				"id": id, "name": "CT B102 copilot", "type": "copilot", "enabled": true, "models": []string{tc.model},
			}).Want(201)
			t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
			entry := map[string]any{"id": tc.model, "capabilityOverrides": map[string]any{"functionCalling": true}}
			c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{tc.model}, "availableModels": []any{entry}}).Want(200)

			first, second, follow := b5ToolTurnRaw(t, c, llm, id+":"+tc.model, tc.kind, "ct-b102-"+strings.ReplaceAll(tc.model, ".", ""))
			for i, r := range []mockllm.Request{first, second, follow} {
				h := r.Header
				initiator := "user"
				if i == 1 {
					initiator = "agent"
				}
				if r.Kind != tc.kind || h.Get("Authorization") != "Bearer cop-turn" || h.Get("X-Api-Key") != "" ||
					h.Get("X-Initiator") != initiator || h.Get("Openai-Intent") != "conversation-edits" ||
					h.Get("Copilot-Integration-Id") != "vscode-chat" || h.Get("Editor-Version") != "vscode/1.104.1" ||
					h.Get("Anthropic-Beta") != tc.beta || h.Get("Copilot-Vision-Request") != "" {
					t.Fatalf("request %d (%s) headers %v", i, r.Kind, h)
				}
			}
		})
	}
}
