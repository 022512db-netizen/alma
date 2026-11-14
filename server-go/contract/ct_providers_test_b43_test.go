//go:build contract

package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B43: POST /api/providers/:id/test. One golden for node, go and go-proxy:
// the status and body (latency normalized) and the upstream request the
// provider received. In go mode the server log must show which tests Go
// served ("[providers] test … served in Go").

var b43Latency = regexp.MustCompile(`"latencyMs":\d+`)

func b43ServedInGo(t *testing.T) int {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(data), "server.log"))
	if err != nil {
		t.Fatalf("server log: %v", err)
	}
	return bytes.Count(b, []byte("[providers] test "))
}

func TestCtProviderTestB43(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	r := &b23Comp{t: t, c: c, llm: llm}
	llm.SetDefault(mockllm.Reply{Text: "hello there", Usage: &mockllm.Usage{Input: 1, Output: 2}})

	mk := func(typ, model string, extra map[string]any) string {
		m := b23ProviderWith(t, c, llm, typ, model, extra)
		return strings.SplitN(m, ":", 2)[0]
	}
	custom := mk("custom", "mock-b43-chat", map[string]any{"apiFormat": "openai-chat"})
	openaiP := mk("openai", "mock-b43-openai", nil)
	anthropicP := mk("anthropic", "mock-b43-anthropic", nil)
	customAnthropic := mk("custom", "mock-b43-ca", map[string]any{"apiFormat": "anthropic"})
	customResponses := mk("custom", "mock-b43-cr", map[string]any{"apiFormat": "openai-responses"})
	anthropicNoModels := mk("anthropic", "unused", map[string]any{"models": []string{}})
	noKey := mk("custom", "mock-b43-nokey", map[string]any{"apiKey": ""})
	google := mk("google", "mock-b43-gemini", map[string]any{"baseURL": llm.URL + "/v1beta"})

	call := func(name, id string, body any, goServes bool) {
		t.Helper()
		before := b43ServedInGo(t)
		r.mark()
		resp := c.post("/api/providers/"+esc(id)+"/test", body)
		r.line("== " + name)
		r.line("status " + b23Itoa(resp.Status))
		r.line("body " + b43Latency.ReplaceAllString(strings.TrimSpace(string(resp.Body)), `"latencyMs":<ms>`))
		r.upstream()
		want := 0
		if goServes && ctServer() == "go" {
			want = 1
		}
		if got := b43ServedInGo(t) - before; got != want {
			t.Errorf("%s: served in Go %d times, want %d (mode %s)", name, got, want, ctServer())
		}
	}

	// route: POST /api/providers/:id/test
	for _, p := range []struct{ name, id string }{
		{"custom openai-chat", custom}, {"openai", openaiP}, {"anthropic", anthropicP},
		{"custom anthropic", customAnthropic}, {"custom openai-responses", customResponses},
	} {
		call(p.name, p.id, map[string]any{}, true)
		call(p.name+" picked model", p.id, map[string]any{"modelId": "mock-b43-picked"}, true)
	}
	call("anthropic default model", anthropicNoModels, map[string]any{}, true)
	call("empty modelId", custom, map[string]any{"modelId": ""}, true)
	call("missing provider", "ct-b43-none", map[string]any{}, false)
	call("no api key", noKey, map[string]any{}, false)

	llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "ct-b43 refused"})
	call("upstream 400", custom, map[string]any{}, true)
	call("upstream 400 anthropic", anthropicP, map[string]any{}, true)
	llm.SetDefault(mockllm.Reply{Status: 503, ErrorMessage: "ct-b43 busy"})
	call("upstream 503 retried", custom, map[string]any{}, true)
	llm.SetDefault(mockllm.Reply{Text: "hello again"})

	// Node's: other provider types, plugin providers, a non-string modelId.
	call("google", google, map[string]any{}, false)
	call("plugin provider", "plugin:ct-b43-none", map[string]any{}, false)
	call("numeric modelId", custom, map[string]any{"modelId": 5}, false)
	goldenCompare(t, "providertest_b43.golden", r.lines)
}
