package providers

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// G364: the provider types a turn streams in Go are tested in Go too, and
// what still goes to Node says why.
func TestG364ProviderTestTypes(t *testing.T) {
	r, built := testRig(t)
	r.up.handle = okCompletion
	served := map[string]string{ // type: getDefaultTestModel's pick
		"google": "gemini-2.0-flash", "deepseek": "gpt-4o-mini", "azure": "gpt-4o-mini", "openrouter": "gpt-4o-mini",
		"moonshot": "gpt-4o-mini", "volcengine": "gpt-4o-mini", "zai-coding-plan": "gpt-4o-mini",
		"kimi-coding-plan": "gpt-4o-mini", "ollama": "gpt-4o-mini", "cloudflare-ai-gateway": "gpt-4o-mini",
	}
	for typ := range served {
		r.insert(t, map[string]any{"id": "p-" + typ, "type": typ, "baseURL": "https://example.invalid/v1"})
	}
	for typ, model := range served {
		w, err := r.do(t, "POST", "/api/providers/p-"+typ+"/test", `{}`)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		want := `{"success":true,"latencyMs":7,"modelId":"` + model + `"}`
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s: %d %s, want %s", typ, w.Code, w.Body.String(), want)
		}
	}
	if len(*built) != len(served) {
		t.Errorf("built %v", *built)
	}

	r.insert(t, map[string]any{"id": "hub", "type": "aihubmix"})
	r.insert(t, map[string]any{"id": "ocg", "type": "opencode-go"})
	r.insert(t, map[string]any{"id": "cop", "type": "copilot"})
	r.insert(t, map[string]any{"id": "acp", "type": "acp", "apiKey": ""})
	r.insert(t, map[string]any{"id": "nobase", "type": "custom", "baseURL": ""})
	r.insert(t, map[string]any{"id": "ok", "type": "custom", "baseURL": r.url})
	for _, c := range []struct{ id, body, why string }{
		{"plugin:x", `{}`, "plugin provider"},
		{"hub", `{}`, "provider type"},
		{"ocg", `{}`, "provider type"},
		{"cop", `{}`, "provider type"},
		{"acp", `{}`, "acp provider"},
		{"nobase", `{}`, "custom provider shape"},
		{"ok", `{"modelId":5}`, "body shape"},
		{"ok", `{"modelId":"ct-unbuildable"}`, "model build"},
	} {
		_, err := r.do(t, "POST", "/api/providers/"+c.id+"/test", c.body)
		if got := httpx.DeferWhy(err); got != c.why {
			t.Errorf("%s %s: why %q (%v), want %q", c.id, c.body, got, err, c.why)
		}
	}
}
