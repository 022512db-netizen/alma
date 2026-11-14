//go:build contract

package contract

import (
	"testing"
	"time"
)

var ctCustomThemeShape = obj{
	"id":          "string",
	"name":        "string",
	"displayName": "string",
	"type":        "string",
	"base30":      "object",
	"base16":      "object",
	"basedOn":     "string|null",
	"createdAt":   "string",
	"updatedAt":   "string",
}

func ctCustomThemeBody(name string) map[string]any {
	return map[string]any{
		"name":        name,
		"displayName": "CT " + name,
		"type":        "dark",
		"base30":      map[string]any{"white": "#ffffff", "black": "#000000"},
		"base16":      map[string]any{"base00": "#000000", "base05": "#ffffff"},
	}
}

func ctCreateCustomTheme(t *testing.T, c *ctClient, body map[string]any) map[string]any {
	t.Helper()
	th := c.post("/api/custom-themes", body).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/custom-themes/" + esc(str(th["id"]))) })
	return th
}

func TestCtCustomThemesCreate(t *testing.T) {
	c := newClient(t)
	name := uniq("ct-theme")

	// route: POST /api/custom-themes
	missing := "Missing required fields: name, displayName, type, base30, base16"
	for _, drop := range []string{"name", "displayName", "type", "base30", "base16"} {
		body := ctCustomThemeBody(name)
		delete(body, drop)
		if e := c.post("/api/custom-themes", body).Want(400).Obj(); e["error"] != missing {
			t.Fatalf("without %s: %v", drop, e)
		}
	}
	bad := ctCustomThemeBody(name)
	bad["type"] = "sepia"
	if e := c.post("/api/custom-themes", bad).Want(400).Obj(); e["error"] != `type must be "dark" or "light"` {
		t.Fatalf("bad type: %v", e)
	}

	th := ctCreateCustomTheme(t, c, ctCustomThemeBody(name))
	assertShape(t, "custom theme", th, ctCustomThemeShape)
	assertShape(t, "custom theme values", th, obj{
		"name": name, "displayName": "CT " + name, "type": "dark", "basedOn": "null",
		"base30": obj{"white": "#ffffff", "black": "#000000"}, "base16": obj{"base00": "#000000", "base05": "#ffffff"},
	})
	if th["createdAt"] != th["updatedAt"] {
		t.Fatalf("createdAt != updatedAt on create: %v", th)
	}

	if e := c.post("/api/custom-themes", ctCustomThemeBody(name)).Want(400).Obj(); e["error"] != "A custom theme with this name already exists" {
		t.Fatalf("duplicate name: %v", e)
	}

	light := ctCustomThemeBody(uniq("ct-theme-light"))
	light["type"] = "light"
	light["basedOn"] = "one_light"
	l := ctCreateCustomTheme(t, c, light)
	if l["type"] != "light" || l["basedOn"] != "one_light" {
		t.Fatalf("light theme: %v", l)
	}
}

func TestCtCustomThemesReadUpdateDelete(t *testing.T) {
	c := newClient(t)
	a := ctCreateCustomTheme(t, c, ctCustomThemeBody(uniq("ct-theme-a")))
	time.Sleep(10 * time.Millisecond)
	b := ctCreateCustomTheme(t, c, ctCustomThemeBody(uniq("ct-theme-b")))
	aid, bid := str(a["id"]), str(b["id"])

	// route: GET /api/custom-themes
	list := c.get("/api/custom-themes").Want(200).Arr()
	ia, ib := -1, -1
	for i, x := range list {
		m, _ := x.(map[string]any)
		assertShape(t, "listed theme", m, ctCustomThemeShape)
		switch m["id"] {
		case aid:
			ia = i
		case bid:
			ib = i
		}
	}
	if ia < 0 || ib < 0 || ib > ia {
		t.Fatalf("list order (newest first): a at %d, b at %d", ia, ib)
	}

	// route: GET /api/custom-themes/:id
	g := c.get("/api/custom-themes/" + esc(aid)).Want(200).Obj()
	assertShape(t, "theme", g, obj{"id": aid, "name": a["name"], "base30": obj{"white": "#ffffff"}})
	if e := c.get("/api/custom-themes/ct-none").Want(404).Obj(); e["error"] != "Custom theme not found" {
		t.Fatalf("get unknown: %v", e)
	}

	// route: PUT /api/custom-themes/:id
	time.Sleep(10 * time.Millisecond)
	u := c.put("/api/custom-themes/"+esc(aid), map[string]any{
		"displayName": "Renamed", "type": "light", "base30": map[string]any{"white": "#eeeeee"},
	}).Want(200).Obj()
	assertShape(t, "updated", u, ctCustomThemeShape)
	assertShape(t, "updated values", u, obj{"id": aid, "name": a["name"], "displayName": "Renamed", "type": "light", "base30": obj{"white": "#eeeeee"}, "base16": obj{"base00": "#000000"}})
	if _, ok := dig(u, "base30", "black").(string); ok {
		t.Fatalf("base30 was merged, want replaced: %v", u["base30"])
	}
	if u["createdAt"] != a["createdAt"] || u["updatedAt"] == a["updatedAt"] {
		t.Fatalf("timestamps after update: %v", u)
	}
	if g := c.get("/api/custom-themes/" + esc(aid)).Want(200).Obj(); g["displayName"] != "Renamed" {
		t.Fatalf("update not persisted: %v", g)
	}
	// Keeping its own name is fine; taking another theme's is not.
	c.put("/api/custom-themes/"+esc(aid), map[string]any{"name": a["name"]}).Want(200)
	if e := c.put("/api/custom-themes/"+esc(aid), map[string]any{"name": b["name"]}).Want(400).Obj(); e["error"] != "A custom theme with this name already exists" {
		t.Fatalf("duplicate rename: %v", e)
	}
	if e := c.put("/api/custom-themes/"+esc(aid), map[string]any{"type": "sepia"}).Want(400).Obj(); e["error"] != `type must be "dark" or "light"` {
		t.Fatalf("bad type: %v", e)
	}
	if e := c.put("/api/custom-themes/ct-none", map[string]any{"displayName": "x"}).Want(404).Obj(); e["error"] != "Custom theme not found" {
		t.Fatalf("put unknown: %v", e)
	}
	// id, createdAt and updatedAt in the body are ignored.
	before := c.get("/api/custom-themes/" + esc(aid)).Want(200).Obj()
	old := "2000-01-01T00:00:00.000Z"
	u = c.put("/api/custom-themes/"+esc(aid), map[string]any{"id": uniq("ct-id"), "createdAt": old, "updatedAt": old, "displayName": "Kept id"}).Want(200).Obj()
	if u["id"] != aid || u["createdAt"] != before["createdAt"] || u["updatedAt"] == old || u["displayName"] != "Kept id" {
		t.Fatalf("PUT with id/timestamps = %v", u)
	}
	c.get("/api/custom-themes/" + esc(aid)).Want(200)

	// route: DELETE /api/custom-themes/:id
	r := c.del("/api/custom-themes/" + esc(bid)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("204 with a body: %s", r.Body)
	}
	c.get("/api/custom-themes/" + esc(bid)).Want(404)
	if e := c.del("/api/custom-themes/" + esc(bid)).Want(404).Obj(); e["error"] != "Custom theme not found" {
		t.Fatalf("second delete: %v", e)
	}
	// The name is free again.
	ctCreateCustomTheme(t, c, ctCustomThemeBody(str(b["name"])))
}
