package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx42Unread(t *testing.T) {
	s := func(v string) *string { return &v }
	a := &App{unread: map[string]bool{"a": true, "b": true, "e": true, "gone": true}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Alma"},
		{ID: "wt", Name: "alma-fix", IsWorktree: true, ParentWorkspaceID: s("p")},
		{ID: "q", Name: "Other"},
	}
	a.threads = []api.Thread{
		{ID: "a", WorkspaceID: s("p")},
		{ID: "b", WorkspaceID: s("wt")},
		{ID: "c", WorkspaceID: s("q")},
		{ID: "e"},
	}
	u := a.ux42Unread()
	if !u["p"] || u["q"] || !u[sbUncat] || len(u) != 2 {
		t.Fatalf("unread projects %v, want p and Uncategorized", u)
	}
	if !ux42SpaceUnread(ux72Space{Projects: []string{"q", "p"}}, u) || ux42SpaceUnread(ux72Space{Projects: []string{"q"}}, u) {
		t.Fatal("a workspace is unread when one of its projects is")
	}
	a.ux42MarkAllRead()
	if len(a.unread) != 0 || len(a.ux42Unread()) != 0 {
		t.Fatalf("after Mark All as Read: %v", a.unread)
	}
}
