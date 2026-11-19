package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestPalettePluginRows(t *testing.T) {
	a := &App{}
	a.tk.plugins = []api.TkPluginCommand{
		{ID: "notes.export", PluginID: "notes", Title: "Export Notes"},
		{ID: "todo.add", PluginID: "todo", Title: "Add Todo"},
		{ID: ""},
	}
	if got := a.palPluginRows(""); len(got) != 2 {
		t.Fatalf("empty search: %d rows, want 2", len(got))
	}
	got := a.palPluginRows("export")
	if len(got) != 1 || got[0].plug.ID != "notes.export" || got[0].kind != palPlugin {
		t.Fatalf("search export: %+v", got)
	}
	groups := a.paletteGroupsBuild(false)
	found := false
	for _, g := range groups {
		if g.heading == palPluginsHeading() && len(g.rows) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no plugin group in %+v", groups)
	}
}
