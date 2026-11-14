//go:build contract

package contract

import (
	"testing"
	"time"
)

var ctPluginThemeInfoShape = obj{
	"id":            "string",
	"pluginId":      "string",
	"name":          "string",
	"displayName":   "string",
	"type":          "string",
	"description?":  "string",
	"author?":       "string",
	"previewColors": arr{"string"},
}

// ctThemePlugin installs a fixture contributing a dark and a light theme.
func ctThemePlugin(t *testing.T, c *ctClient) string {
	t.Helper()
	id := ctPluginID("ct-theme")
	ctInstallPlugin(t, c, id, map[string]any{
		"type": "theme",
		"contributes": map[string]any{"themes": []any{
			map[string]any{"id": "night", "label": "CT Night", "type": "dark", "colors": map[string]any{"background": "#101010", "foreground": "#eeeeee", "primary": "#ff0000"}},
			map[string]any{"id": "day", "label": "CT Day", "type": "light", "colors": map[string]any{"background": "#fafafa"}},
		}},
	}, "")
	t.Cleanup(func() { c.post("/api/plugin-themes/clear", nil) })
	return id
}

func ctFindTheme(list any, id string) map[string]any {
	a, _ := list.([]any)
	for _, x := range a {
		if m, _ := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func TestCtPluginThemesList(t *testing.T) {
	c := newClient(t)
	pid := ctThemePlugin(t, c)
	night, day := pid+":night", pid+":day"

	// route: GET /api/plugin-themes
	b := c.get("/api/plugin-themes").Want(200).Obj()
	assertShape(t, "plugin-themes", b, obj{
		"themes": arr{ctPluginThemeInfoShape}, "darkThemes": arr{ctPluginThemeInfoShape}, "lightThemes": arr{ctPluginThemeInfoShape},
		"currentThemeId": "string|null",
	})
	n := ctFindTheme(b["themes"], night)
	assertShape(t, "night", n, obj{
		"id": night, "pluginId": pid, "name": "night", "displayName": "CT Night", "type": "dark",
		"description": "contract fixture", "author": "ct", "previewColors": arr{"string"},
	})
	pc := n["previewColors"].([]any)
	if len(pc) != 6 || pc[0] != "#101010" || pc[1] != "#ff0000" || pc[5] != "#eeeeee" {
		t.Fatalf("previewColors (bg, primary, accent, secondary, muted, fg): %v", pc)
	}
	if ctFindTheme(b["darkThemes"], night) == nil || ctFindTheme(b["lightThemes"], night) != nil {
		t.Fatalf("night is not filed under darkThemes only")
	}
	if ctFindTheme(b["lightThemes"], day) == nil || ctFindTheme(b["darkThemes"], day) != nil {
		t.Fatalf("day is not filed under lightThemes only")
	}

	// route: GET /api/plugin-themes/:id
	full := c.get("/api/plugin-themes/" + esc(night)).Want(200).Obj()
	assertShape(t, "theme", full, obj{
		"id": night, "pluginId": pid, "name": "night", "displayName": "CT Night", "type": "dark",
		"colors":        obj{"background": "#101010", "foreground": "#eeeeee", "primary": "#ff0000", "accent": "#ff0000", "card": "#101010"},
		"previewColors": "array", "description?": "string", "author?": "string",
	})
	// Missing manifest colors get the light defaults.
	if d := c.get("/api/plugin-themes/" + esc(day)).Want(200).Obj(); dig(d, "colors", "foreground") != "#1e1e2e" {
		t.Fatalf("day theme default foreground: %v", d["colors"])
	}
	if e := c.get("/api/plugin-themes/ct-none:x").Want(404).Obj(); e["error"] != "Theme not found" {
		t.Fatalf("unknown theme: %v", e)
	}

	// Disabling the plugin unregisters its themes; enabling brings them back.
	c.post("/api/plugins/"+esc(pid)+"/disable", nil).Want(200)
	c.get("/api/plugin-themes/" + esc(night)).Want(404)
	if ctFindTheme(c.get("/api/plugin-themes").Want(200).Obj()["themes"], night) != nil {
		t.Fatalf("disabled plugin's theme still listed")
	}
	c.post("/api/plugins/"+esc(pid)+"/enable", nil).Want(200)
	c.get("/api/plugin-themes/" + esc(night)).Want(200)
}

func TestCtPluginThemesApply(t *testing.T) {
	c := newClient(t)
	pid := ctThemePlugin(t, c)
	night := pid + ":night"
	ws := wsDial(t, "/ws/settings")

	// route: POST /api/plugin-themes/:id/apply
	if e := c.post("/api/plugin-themes/ct-none:x/apply", nil).Want(404).Obj(); e["error"] != "Theme not found" {
		t.Fatalf("apply unknown: %v", e)
	}
	mark := ws.mark()
	b := c.post("/api/plugin-themes/"+esc(night)+"/apply", nil).Want(200).Obj()
	assertShape(t, "apply", b, obj{"success": true, "themeId": night})
	ws.waitFor(mark, 5*time.Second, "plugin_theme_applied", isTypeData("plugin_theme_applied", "themeId", night))
	if cur := c.get("/api/plugin-themes").Want(200).Obj()["currentThemeId"]; cur != night {
		t.Fatalf("currentThemeId = %v, want %s", cur, night)
	}

	// route: POST /api/plugin-themes/clear
	mark = ws.mark()
	b = c.post("/api/plugin-themes/clear", nil).Want(200).Obj()
	if len(b) != 1 || b["success"] != true {
		t.Fatalf("clear: %v", b)
	}
	ev := ws.waitFor(mark, 5*time.Second, "plugin_theme_cleared", isType("plugin_theme_cleared"))
	if d, _ := ev["data"].(map[string]any); d == nil || len(d) != 0 {
		t.Fatalf("plugin_theme_cleared data: %v", ev)
	}
	if cur := c.get("/api/plugin-themes").Want(200).Obj()["currentThemeId"]; cur != nil {
		t.Fatalf("currentThemeId after clear = %v", cur)
	}
	// Clearing again is fine.
	c.post("/api/plugin-themes/clear", nil).Want(200)

	// Uninstalling the plugin whose theme is applied leaves no current theme.
	c.post("/api/plugin-themes/"+esc(night)+"/apply", nil).Want(200)
	c.del("/api/plugins/" + esc(pid)).Want(204)
	c.get("/api/plugin-themes/" + esc(night)).Want(404)
	if cur := c.get("/api/plugin-themes").Want(200).Obj()["currentThemeId"]; cur != nil {
		t.Fatalf("currentThemeId after uninstall = %v, want null", cur)
	}
}
