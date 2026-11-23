package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestThreadProject(t *testing.T) {
	s := func(v string) *string { return &v }
	a := &App{}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Alma"},
		{ID: "wt", Name: "alma-fix", IsWorktree: true, ParentWorkspaceID: s("p")},
		{ID: "tmp", Name: "scratch", IsTemporary: true},
	}
	a.threads = []api.Thread{
		{ID: "a", WorkspaceID: s("p")},
		{ID: "b", WorkspaceID: s("wt")},
		{ID: "c", WorkspaceID: s("tmp")},
		{ID: "d", WorkspaceID: s("session-not-listed")},
		{ID: "e"},
	}
	for id, want := range map[string]string{"a": "Alma", "b": "Alma", "c": "", "d": "", "e": "", "gone": ""} {
		if got := a.threadProject(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}
