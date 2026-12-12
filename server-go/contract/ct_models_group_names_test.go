//go:build contract

package contract

import "testing"

// GET /api/models: Magpie writes each model's name as its label; three
// routing groups that reached Alma with no name of their own were stored
// as " · routing group" and listed as three identical rows (X: @Orz_C).
// A blank or source-only name shows the id in its place.
func TestModelsNamelessRoutingGroups(t *testing.T) {
	c := newClient(t)
	c.post("/api/providers", map[string]any{"id": "ct-rg", "name": "Magpie RG", "type": "openai", "enabled": true, "apiKey": "k"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/ct-rg") })
	ids := []string{"group/fast", "group/cheap", "auto/deepseek-flash", "opencode-go/deepseek-v4-pro", "ct-blank"}
	c.put("/api/providers/ct-rg/models", map[string]any{
		"models": ids,
		"availableModels": []map[string]any{
			{"id": "group/fast", "name": " · routing group"},
			{"id": "group/cheap", "name": "· routing group"},
			{"id": "auto/deepseek-flash", "name": " · routing group"},
			{"id": "opencode-go/deepseek-v4-pro", "name": "DeepSeek V4 Pro · OpenCode Go"},
			{"id": "ct-blank", "name": "  "},
		},
	}).Want(200)
	want := map[string]string{
		"group/fast":                  "fast · routing group",
		"group/cheap":                 "cheap · routing group",
		"auto/deepseek-flash":         "deepseek-flash · routing group",
		"opencode-go/deepseek-v4-pro": "DeepSeek V4 Pro · OpenCode Go",
		"ct-blank":                    "ct-blank",
	}
	seen := 0
	for _, m := range c.get("/api/models").Want(200).Obj()["data"].([]any) {
		mm, _ := m.(map[string]any)
		if mm["providerId"] != "ct-rg" {
			continue
		}
		id, _ := mm["id"].(string)
		seen++
		if mm["name"] != want[id] {
			t.Errorf("%s: name %q, want %q", id, mm["name"], want[id])
		}
	}
	if seen != len(want) {
		t.Fatalf("listed %d of ct-rg's models, want %d", seen, len(want))
	}
}
