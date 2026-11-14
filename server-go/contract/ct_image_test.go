//go:build contract

package contract

import "testing"

func mcImageModelIn(list []any, value string) map[string]any {
	for _, m := range list {
		if dig(m, "value") == value {
			return m.(map[string]any)
		}
	}
	return nil
}

// TestImageModels: OpenAI-style image models of enabled DB providers, and
// Gemini image models from the (mock) Google model listing intersected with
// the provider's enabled models.
func TestImageModels(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	llm.SetModels("gemini-ct-flash-image", "imagen-ct-4", "gemini-ct-flash", "gemini-ct-off-image")

	mk := func(typ, base string, enabled bool, models ...string) string {
		id := uniq("ct-img-" + typ)
		body := map[string]any{"id": id, "name": "CT img " + id, "type": typ, "apiKey": "ct-key", "baseURL": base, "enabled": enabled, "models": models}
		if typ == "custom" {
			body["apiFormat"] = "openai-chat"
		}
		c.post("/api/providers", body).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		return id
	}
	on := mk("custom", llm.URL+"/v1", true, "gpt-image-1", "mock-chat")
	off := mk("custom", llm.URL+"/v1", false, "dall-e-3")
	mk("google", llm.URL+"/v1beta", true, "gemini-ct-flash-image", "imagen-ct-4", "gemini-ct-flash")

	// route: GET /api/image/models
	r := c.get("/api/image/models").Want(200).Obj()
	assertShape(t, "image models", r, obj{
		"models": arr{obj{"value": "string", "label": "string", "provider": "string"}},
		"best":   "string|null", "hasGoogle": "bool",
	})
	models := r["models"].([]any)
	assertShape(t, "custom image model", mcImageModelIn(models, on+":gpt-image-1"),
		obj{"value": on + ":gpt-image-1", "label": "gpt-image-1 · CT img " + on, "provider": "CT img " + on})
	for _, v := range []string{on + ":mock-chat", off + ":dall-e-3"} {
		if mcImageModelIn(models, v) != nil {
			t.Fatalf("%s listed as an image model", v)
		}
	}
	// The sandbox server has no other Google provider, so ours is the one
	// queried: generateContent image models only, imagen excluded, and only
	// ids the provider enabled.
	assertShape(t, "gemini image model", mcImageModelIn(models, "gemini-ct-flash-image"),
		obj{"value": "gemini-ct-flash-image", "label": "gemini-ct-flash-image", "provider": "Gemini"})
	for _, v := range []string{"imagen-ct-4", "gemini-ct-flash", "gemini-ct-off-image"} {
		if mcImageModelIn(models, v) != nil {
			t.Fatalf("%s listed as a Gemini image model", v)
		}
	}
	if r["hasGoogle"] != true || r["best"] == nil {
		t.Fatalf("hasGoogle %v best %v", r["hasGoogle"], r["best"])
	}
	if mcImageModelIn(models, str(r["best"])) == nil {
		t.Fatalf("best %v is not one of the models", r["best"])
	}
}

// TestImageGenerate: the route serves plugin providers only; with no
// plugin installed, only its validation answers can be exercised.
func TestImageGenerate(t *testing.T) {
	c := newClient(t)
	// route: POST /api/image/generate
	for _, tc := range []struct {
		body any
		want string
	}{
		{map[string]any{}, "model is required"},
		{map[string]any{"model": 3, "prompt": "x"}, "model is required"},
		{map[string]any{"model": "openai:gpt-image-1"}, "prompt is required"},
		{map[string]any{"model": "openai:gpt-image-1", "prompt": ""}, "prompt is required"},
		{map[string]any{"model": "openai:gpt-image-1", "prompt": "a cat"}, "This endpoint serves plugin providers only (model format: plugin:<pluginId>:<providerId>:<modelId>)"},
		{map[string]any{"model": "nocolon", "prompt": "a cat"}, "This endpoint serves plugin providers only (model format: plugin:<pluginId>:<providerId>:<modelId>)"},
	} {
		assertShape(t, "image generate", c.post("/api/image/generate", tc.body).Want(400).Obj(), obj{"error": tc.want})
	}
	// Any plugin:<a>:<b>:<m> id counts as a plugin provider; an unknown one
	// is a 404.
	assertShape(t, "unknown plugin provider",
		c.post("/api/image/generate", map[string]any{"model": "plugin:ct-none:prov:model", "prompt": "a cat"}).Want(404).Obj(),
		obj{"error": "Provider 'plugin:ct-none:prov' not found"})
}
