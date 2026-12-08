package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Collapse All Projects shuts every project and Uncategorized; when all
// are shut the item opens them all again (Discord: Been).
func TestProjectsFoldAll(t *testing.T) {
	a := New()
	a.sb.projCollapsed = map[string]bool{"b": true}
	a.sb.proj.groups = []sbProjGroup{{id: "a", ws: &api.Workspace{ID: "a"}}, {id: "b", ws: &api.Workspace{ID: "b"}}, {id: sbUncat}, {id: "status"}}
	if a.paAllCollapsed() {
		t.Fatal("one shut project read as all shut")
	}
	a.paSetAll(true)
	if !a.paAllCollapsed() || a.sb.projCollapsed["status"] {
		t.Fatalf("after collapse all: %v", a.sb.projCollapsed)
	}
	a.paSetAll(false)
	if len(a.sb.projCollapsed) != 0 {
		t.Fatalf("after expand all: %v", a.sb.projCollapsed)
	}
}

// The project menu's item does it in the real sidebar.
func TestProjectsFoldAllMenu(t *testing.T) {
	s := func(v string) *string { return &v }
	a, _ := liveApp()
	a.current = ""
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	a.sb.projFilter = map[string]uint8{}
	a.sb.workspaces = []api.Workspace{{ID: "p1", Name: "Website"}, {ID: "p2", Name: "Backend"}}
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads,
		api.Thread{ID: "x", Title: "Site chat", WorkspaceID: s("p1"), UpdatedAt: now},
		api.Thread{ID: "y", Title: "Server chat", WorkspaceID: s("p2"), UpdatedAt: now})
	a.sidebarShown = true
	a.sbTouch()
	tt := ui.NewTester(a.View, 1100, 760)
	tt.SetScale(2)
	frames := func() {
		for i := 0; i < 30; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if !tt.HasText("Site chat") || !tt.HasText("Server chat") {
		t.Fatalf("projects not open to start with: %q", tt.Texts())
	}
	pick := func(item string) {
		t.Helper()
		if err := tt.RightClick("Website"); err != nil {
			t.Fatal(err)
		}
		frames()
		if err := tt.Click(item); err != nil {
			t.Fatal(err)
		}
		frames()
	}
	pick("Collapse All Projects")
	if tt.HasText("Site chat") || tt.HasText("Server chat") {
		t.Fatal("Collapse All Projects left a project open")
	}
	pick("Expand All Projects")
	if !tt.HasText("Site chat") || !tt.HasText("Server chat") {
		t.Fatal("Expand All Projects left a project shut")
	}
}
