package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestSbProjChats(t *testing.T) {
	host := "h1"
	for _, c := range []struct {
		name string
		ws   *api.Workspace
		want bool
	}{
		{"the built-in Default", &api.Workspace{ID: "d", Name: "Default", IsDefault: true}, true},
		{"the built-in, renamed", &api.Workspace{ID: "d", Name: "Inbox", IsDefault: true}, false},
		{"a project called Default", &api.Workspace{ID: "p", Name: "Default"}, false},
		{"a remote host's Default", &api.Workspace{ID: "r", Name: "Default", IsDefault: true, RemoteHostID: &host}, false},
		{"none", nil, false},
	} {
		if got := sbProjChats(c.ws); got != c.want {
			t.Errorf("%s: sbProjChats = %v, want %v", c.name, got, c.want)
		}
	}
}

// The built-in Default project reads as the chats, after the projects.
func TestSbProjChatsGroup(t *testing.T) {
	s := func(v string) *string { return &v }
	a, _ := liveApp()
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	a.sb.workspaces = []api.Workspace{{ID: "d", Name: "Default", IsDefault: true}, {ID: "p1", Name: "Website"}}
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads,
		api.Thread{ID: "c", Title: "A plain chat", WorkspaceID: s("d"), UpdatedAt: now},
		api.Thread{ID: "w", Title: "A website chat", WorkspaceID: s("p1"), UpdatedAt: now})
	a.sidebarShown = true
	a.sbTouch()
	a.sbProjBuild()
	var names []string
	for _, g := range a.sb.proj.groups {
		names = append(names, g.name)
	}
	if len(names) < 2 || names[0] != "Website" || names[1] != "Chats" {
		t.Fatalf("groups = %q, want Website, then Chats", names)
	}
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 10; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Chats") || tt.HasText("Default") || !tt.HasText("A plain chat") {
		t.Fatalf("sidebar: Chats=%v Default=%v chat=%v", tt.HasText("Chats"), tt.HasText("Default"), tt.HasText("A plain chat"))
	}
}
