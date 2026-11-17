package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Compact and GTD rows name the thread's project, as the Projects sidebar
// groups it: a worktree's thread under its parent project, nothing for a
// thread outside any project or in one this window doesn't know.
func TestSidebarThreadProjectName(t *testing.T) {
	a := New()
	sp := func(s string) *string { return &s }
	a.sb.workspaces = []api.Workspace{
		{ID: "p1", Name: "aurora", Path: "/src/aurora"},
		{ID: "p2", Path: "/src/mango-shop"},
		{ID: "w1", Name: "feat-x", IsWorktree: true, ParentWorkspaceID: sp("p1")},
	}
	for _, c := range []struct {
		ws   *string
		want string
	}{
		{nil, ""},
		{sp(""), ""},
		{sp("gone"), ""},
		{sp("p1"), "aurora"},
		{sp("p2"), "mango-shop"},
		{sp("w1"), "aurora"},
	} {
		if got := a.sbThreadProjectName(&api.Thread{ID: "t", WorkspaceID: c.ws}); got != c.want {
			t.Errorf("workspace %v: got %q, want %q", c.ws, got, c.want)
		}
	}
}
