//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B103: a turn on a plugin provider's model. With ALMA_GO_TURNS=1 the go
// modes stream it in Go from the plugin's SDK config; the plugin's own fetch
// still runs in Node (/__alma_go/plugin-fetch). Every mode must reach the
// mock through the plugin's fetch (its marker header), with the plugin's key,
// and persist the reply. No real network: the provider points at mockllm.
const b103PluginMain = `export async function activate(context) {
  const d = context.providers.register({
    id: 'mock', name: 'B103 Mock', authType: 'api_key', sdkType: 'openai-compatible',
    async isAuthenticated() { return true; },
    async getModels() { return [{ id: 'mock-b103', name: 'Mock B103', capabilities: { streaming: true, functionCalling: true } }]; },
    async getSDKConfig() {
      return {
        apiKey: 'b103-key', baseURL: 'BASEURL',
        fetch: (url, init) => {
          const h = new Headers(init && init.headers);
          h.set('x-b103-plugin-fetch', 'yes');
          return globalThis.fetch(url, { ...init, headers: h });
        },
      };
    },
  });
  return { dispose() { d.dispose(); } };
}
`

func TestB103PluginProviderTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	id := ctPluginID("ct-b103")
	ctInstallPlugin(t, c, id, map[string]any{"type": "provider", "permissions": []any{"providers:manage"}},
		strings.ReplaceAll(b103PluginMain, "BASEURL", llm.URL+"/v1"))
	model := "plugin:" + id + ":mock:mock-b103"
	eventually(t, 15*time.Second, "plugin provider listed", func() bool {
		return strings.Contains(string(c.get("/api/providers").Body), "plugin:"+id+":mock")
	})

	const tag = "ct-b103-plugin-provider"
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) },
		mockllm.Reply{Text: "b103 done"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model,
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": tag}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}

	var hit *mockllm.Request
	reqs := llm.RequestsOf(mockllm.KindChat)
	for i := range reqs {
		if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
			hit = &reqs[i]
		}
	}
	if hit == nil {
		t.Fatalf("the model was never asked (%d requests)", len(reqs))
	}
	if hit.Model != "mock-b103" {
		t.Errorf("model %q, want mock-b103", hit.Model)
	}
	if got := hit.Header.Get("X-B103-Plugin-Fetch"); got != "yes" {
		t.Errorf("request did not go through the plugin's fetch (marker %q)", got)
	}
	if got := hit.Header.Get("Authorization"); got != "Bearer b103-key" {
		t.Errorf("Authorization %q, want the plugin's key", got)
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 || !strings.Contains(assistantText(msgs[1]), "b103 done") {
		t.Fatalf("persisted %d messages: %v", len(msgs), msgs)
	}
}
