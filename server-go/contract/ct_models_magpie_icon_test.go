//go:build contract

package contract

import "testing"

// GET /api/models: a provider's icon is its own; the Magpie preset saved
// before it carried an icon still shows Magpie's mark, and any other
// provider without one has none.
func TestModelsMagpieIcon(t *testing.T) {
	c := newClient(t)
	for _, p := range []map[string]any{
		{"id": "magpie", "name": "Magpie", "type": "openai", "enabled": true, "apiKey": "k", "models": []string{"ct-mg"}},
		{"id": "ct-noicon", "name": "No icon", "type": "openai", "enabled": true, "apiKey": "k", "models": []string{"ct-ni"}},
		{"id": "ct-icon", "name": "Icon", "type": "openai", "enabled": true, "apiKey": "k", "icon": "ct-mark", "models": []string{"ct-ic"}},
	} {
		c.post("/api/providers", p).Want(201)
		id := p["id"].(string)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	}
	want := map[string]any{"magpie": "magpie", "ct-noicon": nil, "ct-icon": "ct-mark"}
	seen := map[string]bool{}
	for _, m := range c.get("/api/models").Want(200).Obj()["data"].([]any) {
		mm, _ := m.(map[string]any)
		pid, _ := mm["providerId"].(string)
		w, ok := want[pid]
		if !ok {
			continue
		}
		seen[pid] = true
		if mm["providerIcon"] != w {
			t.Errorf("%s: providerIcon %v, want %v", pid, mm["providerIcon"], w)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("models listed for %v, want all of %v", seen, want)
	}
}
