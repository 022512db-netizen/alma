//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B10: azure (createAzure). contract.sh starts both servers with
// ALMA_TEST_AZURE_HTTP=1, so requests to the resource ct-mock-<port> reach
// the mock LLM at 127.0.0.1:<port> with the path and query createAzure built
// (server.ts and Go's azureTestFetch). The deployment-based chat URL with its
// api-version and the Responses data plane are checked in every mode; with
// ALMA_GO_TURNS=1 the go modes stream these turns in Go.
func TestB10AzureTurn(t *testing.T) {
	c := newClient(t)
	cases := []struct {
		name    string
		model   string
		version string // PUT as apiVersion (POST /api/providers does not take it)
		extra   map[string]any
		kind    mockllm.Kind
		path    string
		query   string
	}{
		{name: "chat default version", model: "mock-azure-chat", kind: mockllm.KindChat,
			path: "/openai/deployments/mock-azure-chat/chat/completions", query: "api-version=2024-08-01-preview"},
		{name: "chat version", model: "mock-azure-v", version: "2025-01-01-preview", kind: mockllm.KindChat,
			path: "/openai/deployments/mock-azure-v/chat/completions", query: "api-version=2025-01-01-preview"},
		{name: "responses", model: "mock-azure-responses", extra: map[string]any{"isResponseAPI": true}, version: "ignored", kind: mockllm.KindResponses,
			path: "/openai/v1/responses", query: "api-version=v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			llm := ctLLM(t)
			modelID := tc.model
			port := llm.URL[strings.LastIndex(llm.URL, ":")+1:]
			model := b6Provider(t, c, "azure", "https://ct-mock-"+port+".openai.azure.com", modelID, tc.extra)
			if tc.version != "" {
				pid := strings.SplitN(model, ":", 2)[0]
				c.put("/api/providers/"+esc(pid), map[string]any{"apiVersion": tc.version}).Want(200)
			}
			var first, second, follow mockllm.Request
			if tc.kind == mockllm.KindResponses {
				// The azure Responses provider stores responses, so the
				// follow-up refers to the stored items instead of replaying.
				first, second, follow = b5ToolTurnRaw(t, c, llm, model, tc.kind, "ct-b10-azure")
				if !strings.Contains(string(follow.Body), `"type":"item_reference"`) || strings.Contains(string(follow.Body), `"store":false`) {
					t.Fatalf("follow-up does not refer to the stored items: %.3000s", follow.Body)
				}
			} else {
				first, second, follow = b5ToolTurn(t, c, llm, model, tc.kind, "ct-b10-azure")
			}
			for i, r := range []mockllm.Request{first, second, follow} {
				if r.Path != tc.path || r.Query != tc.query || r.Header.Get("api-key") != "ct-key" || r.Header.Get("Authorization") != "" {
					t.Fatalf("request %d: %s?%s headers=%v", i, r.Path, r.Query, r.Header)
				}
				if tc.kind == mockllm.KindResponses && r.Model != modelID {
					t.Fatalf("request %d model = %s", i, r.Model)
				}
			}
		})
	}
}
