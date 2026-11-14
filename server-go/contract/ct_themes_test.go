//go:build contract

package contract

import "testing"

// route: GET /api/themes
func TestCtThemesCatalog(t *testing.T) {
	c := newClient(t)
	b := c.get("/api/themes").Want(200).Obj()
	assertShape(t, "themes", b, obj{"themes": arr{obj{"id": "string", "name": "string", "type": "string"}}})
	themes := b["themes"].([]any)
	// The bundled base46 catalog: 74 themes, 18 of them light.
	if len(themes) != 74 {
		t.Fatalf("got %d themes, want the 74 bundled base46 themes", len(themes))
	}
	seen := map[string]map[string]any{}
	light := 0
	for _, x := range themes {
		m := x.(map[string]any)
		if m["type"] != "dark" && m["type"] != "light" {
			t.Fatalf("theme type %v", m)
		}
		if m["type"] == "light" {
			light++
		}
		if seen[str(m["id"])] != nil {
			t.Fatalf("duplicate theme id %v", m["id"])
		}
		seen[str(m["id"])] = m
	}
	if light != 18 {
		t.Fatalf("got %d light themes, want 18", light)
	}
	assertShape(t, "onedark", seen["onedark"], obj{"id": "onedark", "name": "onedark", "type": "dark"})
	assertShape(t, "one_light", seen["one_light"], obj{"id": "one_light", "name": "one_light", "type": "light"})
	// Custom themes are not part of the catalog.
	th := ctCreateCustomTheme(t, c, ctCustomThemeBody(uniq("ct-catalog")))
	for _, x := range c.get("/api/themes").Want(200).Obj()["themes"].([]any) {
		if m := x.(map[string]any); m["id"] == th["id"] || m["id"] == th["name"] {
			t.Fatalf("custom theme listed in the catalog: %v", m)
		}
	}
}
