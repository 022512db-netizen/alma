//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The model-list fetch calls the provider with its own auth style.
func TestProviderFetchAuthPerType(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	llm.SetModels("ct-a", "ct-b")

	for _, tc := range []struct {
		typ  string
		path string
		auth func(r mockllm.Request) bool
	}{
		{"openai", "/v1/models", func(r mockllm.Request) bool {
			return r.Header.Get("Authorization") == "Bearer ct-key" && r.Header.Get("x-api-key") == ""
		}},
		{"anthropic", "/v1/models", func(r mockllm.Request) bool {
			return r.Header.Get("x-api-key") == "ct-key" && r.Header.Get("anthropic-version") == "2023-06-01" && r.Header.Get("Authorization") == ""
		}},
		{"google", "/v1beta/models", func(r mockllm.Request) bool {
			return r.Header.Get("x-goog-api-key") == "ct-key" && r.Query == "key=ct-key"
		}},
	} {
		p, _ := ctProvider(t, c, llm, tc.typ)
		id := str(p["id"])
		before := len(llm.RequestsOf(mockllm.KindModels))
		// route: POST /api/providers/:id/models/fetch
		v := c.post("/api/providers/"+esc(id)+"/models/fetch", map[string]any{}).Want(200).Obj()
		if got, _ := v["data"].([]any); len(got) != 2 || got[0] != "ct-a" || got[1] != "ct-b" {
			t.Fatalf("%s: fetched %v", tc.typ, v)
		}
		if _, has := v["warning"]; has {
			t.Fatalf("%s: unexpected warning %v", tc.typ, v["warning"])
		}
		reqs := llm.RequestsOf(mockllm.KindModels)[before:]
		if len(reqs) != 1 || reqs[0].Path != tc.path || !tc.auth(reqs[0]) {
			t.Fatalf("%s: models requests %+v", tc.typ, reqs)
		}
		models, _ := v["models"].([]any)
		for _, m := range models {
			assertShape(t, tc.typ+" fetched model", m, obj{"id": "string", "name": "string", "capabilities": "object", "autoDetectedCapabilities": "object"})
		}
		if tc.typ == "google" && dig(v, "models", 0, "capabilities", "streaming") != true {
			t.Fatalf("google: generateContent should mark streaming: %v", v)
		}
		// The stored list now backs GET /api/providers/:id/models.
		g := c.get("/api/providers/" + esc(id) + "/models").Want(200).Obj()
		if got, _ := g["data"].([]any); len(got) != 2 {
			t.Fatalf("%s: stored models %v", tc.typ, g)
		}
	}
}

// A custom provider sends its custom headers after the defaults and, in
// the Anthropic format, authenticates with x-api-key.
func TestProviderFetchCustomHeaders(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	llm.SetModels("ct-x")
	id := uniq("ct-custom-h")
	c.post("/api/providers", map[string]any{
		"id": id, "name": "CT custom headers", "type": "custom", "apiKey": "ct-key", "baseURL": llm.URL + "/v1/",
		"apiFormat": "anthropic", "customHeaders": `{"X-Ct-Extra":"yes","Content-Type":"application/vnd.ct+json"}`,
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })

	before := len(llm.RequestsOf(mockllm.KindModels))
	v := c.post("/api/providers/"+esc(id)+"/models/fetch", map[string]any{}).Want(200).Obj()
	if got, _ := v["data"].([]any); len(got) != 1 || got[0] != "ct-x" {
		t.Fatalf("fetched %v", v)
	}
	reqs := llm.RequestsOf(mockllm.KindModels)[before:]
	if len(reqs) != 1 {
		t.Fatalf("requests: %+v", reqs)
	}
	h := reqs[0].Header
	if reqs[0].Path != "/v1/models" || h.Get("x-api-key") != "ct-key" || h.Get("Authorization") != "" ||
		h.Get("X-Ct-Extra") != "yes" || h.Get("Content-Type") != "application/vnd.ct+json" {
		t.Fatalf("request %s %v", reqs[0].Path, h)
	}
}

// When a custom provider's /models cannot be reached the fetch keeps the
// stored models and says why.
func TestProviderFetchCustomFallbackWarning(t *testing.T) {
	c := newClient(t)
	id := uniq("ct-custom-down")
	c.post("/api/providers", map[string]any{
		"id": id, "name": "CT down", "type": "custom", "apiKey": "ct-key", "baseURL": "http://127.0.0.1:1/v1", "apiFormat": "openai-chat",
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{
		"models":          []string{"ct-manual"},
		"availableModels": []any{map[string]any{"id": "ct-manual", "name": "CT Manual", "isManual": true, "capabilityOverrides": map[string]any{"vision": true}}},
	}).Want(200)

	start := time.Now()
	v := c.post("/api/providers/"+esc(id)+"/models/fetch", map[string]any{}).Want(200).Obj()
	w := str(v["warning"])
	if !strings.HasPrefix(w, "Could not list models from the provider (") ||
		!strings.HasSuffix(w, "). Showing previously stored models — add model names manually if the list is incomplete.") {
		t.Fatalf("warning %q", w)
	}
	if got, _ := v["data"].([]any); len(got) != 1 || got[0] != "ct-manual" {
		t.Fatalf("data %v", v)
	}
	if dig(v, "models", 0, "name") != "CT Manual" || dig(v, "models", 0, "capabilities", "vision") != true {
		t.Fatalf("models %v", v["models"])
	}
	if d := time.Since(start); d < time.Second {
		t.Errorf("connection failures are retried (250+500+1000ms): took %v", d)
	}
	// The stored entry keeps the user's overrides.
	g := c.get("/api/providers/" + esc(id) + "/models").Want(200).Obj()
	if dig(g, "models", 0, "capabilities", "vision") != true {
		t.Fatalf("after fallback %v", g)
	}

	// A non-custom provider at an unreachable custom base URL reports it.
	oid := uniq("ct-openai-down")
	c.post("/api/providers", map[string]any{"id": oid, "name": "CT oa down", "type": "openai", "apiKey": "k", "baseURL": "http://127.0.0.1:1/v1"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(oid)) })
	e := c.post("/api/providers/"+esc(oid)+"/models/fetch", map[string]any{}).Want(500).Obj()
	if !strings.HasPrefix(str(e["error"]), "Failed to connect to provider: ") {
		t.Fatalf("openai down: %v", e)
	}

	// Ollama has its own message.
	lid := uniq("ct-ollama-down")
	c.post("/api/providers", map[string]any{"id": lid, "name": "CT ollama", "type": "ollama", "apiKey": "", "baseURL": "http://127.0.0.1:1/v1"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(lid)) })
	e = c.post("/api/providers/"+esc(lid)+"/models/fetch", map[string]any{}).Want(500).Obj()
	if !strings.HasPrefix(str(e["error"]), "Failed to connect to Ollama. Make sure Ollama is running at http://127.0.0.1:1/v1: ") {
		t.Fatalf("ollama down: %v", e)
	}

	// Missing inputs.
	nid := uniq("ct-custom-nobase")
	c.post("/api/providers", map[string]any{"id": nid, "name": "CT nobase", "type": "custom", "apiKey": "k"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(nid)) })
	if e := c.post("/api/providers/"+esc(nid)+"/models/fetch", map[string]any{}).Want(400).Obj(); e["error"] != "Base URL is required for custom providers" {
		t.Fatalf("no base: %v", e)
	}
	if e := c.post("/api/providers/ct-no-such-provider/models/fetch", map[string]any{}).Want(404).Obj(); e["error"] != "Provider not found" {
		t.Fatalf("missing: %v", e)
	}
}

// capabilityOverrides saved through PUT models shape both capability views;
// a new base URL drops the fetched catalog.
func TestProviderOverridesAndBaseURLChange(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	llm.SetModels("ct-m")
	ws := wsDial(t, "/ws/providers")
	mark := ws.mark()
	p, _ := ctProvider(t, c, llm, "openai")
	id := str(p["id"])
	ws.waitFor(mark, 5*time.Second, "provider_created", func(m map[string]any) bool {
		return m["type"] == "provider_created" && dig(m, "data", "id") == id
	})

	c.post("/api/providers/"+esc(id)+"/models/fetch", map[string]any{}).Want(200)
	mark = ws.mark()
	up := c.put("/api/providers/"+esc(id)+"/models", map[string]any{
		"models":          []string{"ct-m"},
		"availableModels": []any{map[string]any{"id": "ct-m", "capabilityOverrides": map[string]any{"vision": true, "contextWindow": 1234}}},
	}).Want(200).Obj()
	if dig(up, "availableModels", 0, "capabilityOverrides", "contextWindow") != float64(1234) {
		t.Fatalf("PUT models answer %v", up)
	}
	msg := ws.waitFor(mark, 5*time.Second, "provider_updated", func(m map[string]any) bool {
		return m["type"] == "provider_updated" && dig(m, "data", "id") == id
	})
	if _, has := msg["data"].(map[string]any)["availableModels"]; has {
		t.Fatalf("broadcast carries availableModels: %v", msg)
	}
	if ts := str(msg["timestamp"]); len(ts) != 24 || !strings.HasSuffix(ts, "Z") {
		t.Fatalf("broadcast timestamp: %v", msg)
	}

	g := c.get("/api/providers/" + esc(id) + "/models").Want(200).Obj()
	if dig(g, "models", 0, "capabilities", "vision") != true || dig(g, "models", 0, "capabilities", "contextWindow") != float64(1234) {
		t.Fatalf("merged capabilities %v", g)
	}
	if dig(g, "models", 0, "autoDetectedCapabilities", "contextWindow") == float64(1234) {
		t.Fatalf("overrides leaked into autoDetectedCapabilities %v", g)
	}
	all := c.get("/api/models").Want(200).Obj()
	found := false
	for _, m := range all["data"].([]any) {
		mm, _ := m.(map[string]any)
		if mm["providerId"] == id && mm["id"] == "ct-m" {
			found = true
			if dig(mm, "capabilities", "vision") != true {
				t.Fatalf("/api/models capabilities %v", mm)
			}
		}
	}
	if !found {
		t.Fatalf("/api/models lacks ct-m")
	}

	// The same base URL keeps the catalog; a new one clears it.
	c.put("/api/providers/"+esc(id), map[string]any{"baseURL": llm.URL + "/v1"}).Want(200)
	if g := c.get("/api/providers/" + esc(id) + "/models").Want(200).Obj(); len(g["data"].([]any)) != 1 {
		t.Fatalf("same baseURL cleared the catalog: %v", g)
	}
	c.put("/api/providers/"+esc(id), map[string]any{"baseURL": llm.URL + "/v1/"}).Want(200)
	if g := c.get("/api/providers/" + esc(id) + "/models").Want(200).Obj(); len(g["data"].([]any)) != 0 {
		t.Fatalf("new baseURL kept the catalog: %v", g)
	}

	mark = ws.mark()
	c.del("/api/providers/" + esc(id)).Want(204)
	ws.waitFor(mark, 5*time.Second, "provider_deleted", func(m map[string]any) bool {
		return m["type"] == "provider_deleted" && dig(m, "data", "id") == id
	})
}
