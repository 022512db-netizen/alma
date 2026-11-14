//go:build contract

package contract

import (
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B101: claude-subscription turns (getAIModel's 'claude-subscription'
// case; Go: internal/turns/claudesubmodel.go + internal/claudesub/cloak.go).
// Anthropic's API is the suite's auth mock (ALMA_TEST_AUTH_BASE), which
// hands /api.anthropic.com/v1/messages to mockllm: every request carries
// the OAuth token and no x-api-key, the Claude Code headers, the billing
// header first in system with a signed cch, and metadata.user_id.
func TestB101ClaudeSubscriptionTurn(t *testing.T) {
	c := newClient(t)
	auth := ctAuthServer(t)
	llm := ctLLM(t)
	target, _ := url.Parse(llm.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	auth.on("POST", "/api.anthropic.com/v1/messages", func(w http.ResponseWriter, r *http.Request, body string) {
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/v1/messages"
		r2.Body = io.NopCloser(strings.NewReader(body))
		r2.ContentLength = int64(len(body))
		proxy.ServeHTTP(w, r2)
	})

	t.Cleanup(func() { c.del("/api/claude-subscription/tokens") })
	c.post("/api/claude-subscription/tokens", map[string]any{
		"access_token": "ct-sub-a", "refresh_token": "ct-sub-r", "expires_at": 4102444800000, "account_uuid": "acct-ct",
	}).Want(200)

	const model = "claude-opus-5-5"
	id := uniq("ct-b101-sub")
	c.post("/api/providers", map[string]any{
		"id": id, "name": "CT B101 claude sub", "type": "claude-subscription", "enabled": true, "models": []string{model},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true}}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)

	first, second, follow := b5ToolTurnRaw(t, c, llm, id+":"+model, mockllm.KindAnthropic, "ct-b101-sub")
	cch := regexp.MustCompile(`"text":"x-anthropic-billing-header: cc_version=\d+\.\d+\.\d+\.[0-9a-f]{3}; cc_entrypoint=cli; cch=[0-9a-f]{5};"`)
	var sessions []string
	for i, r := range []mockllm.Request{first, second, follow} {
		h := r.Header
		if h.Get("Authorization") != "Bearer ct-sub-a" || h.Get("X-Api-Key") != "" || h.Get("X-App") != "cli" ||
			!strings.HasPrefix(h.Get("User-Agent"), "claude-cli/") || !strings.HasPrefix(h.Get("Anthropic-Beta"), "claude-code-20250219,oauth-2025-04-20") ||
			h.Get("X-Stainless-Lang") != "js" || h.Get("Accept") != "text/event-stream" {
			t.Fatalf("request %d headers %v", i, h)
		}
		body := string(r.Body)
		if !strings.Contains(body, `"system":[{"type":"text","text":"x-anthropic-billing-header:`) || !cch.MatchString(body) ||
			strings.Contains(body, "cch=00000") || !strings.Contains(body, `"text":"You are Claude Code`) ||
			!strings.Contains(body, `\"account_uuid\":\"acct-ct\"`) {
			t.Fatalf("request %d body %s", i, body)
		}
		sessions = append(sessions, h.Get("X-Claude-Code-Session-Id"))
	}
	// One thread is one session.
	if sessions[0] == "" || sessions[0] != sessions[1] || sessions[1] != sessions[2] {
		t.Fatalf("sessions %v", sessions)
	}
}
