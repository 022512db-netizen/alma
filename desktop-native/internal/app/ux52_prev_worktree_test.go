package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ⌘⇧L's worktree is the one worked in last, in the open chat's project,
// other than the open chat's own.
func TestUx52PrevWorktree(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, _ := liveApp()
	sp := func(s string) *string { return &s }
	a.sb.workspaces = []api.Workspace{
		{ID: "p1"}, {ID: "p2"},
		{ID: "w1", IsWorktree: true, ParentWorkspaceID: sp("p1")},
		{ID: "w2", IsWorktree: true, ParentWorkspaceID: sp("p1")},
		{ID: "w3", IsWorktree: true, ParentWorkspaceID: sp("p2")},
	}
	a.threads = []api.Thread{
		{ID: "t1", WorkspaceID: sp("w1"), UpdatedAt: "2026-11-15T10:00:00Z"},
		{ID: "t2", WorkspaceID: sp("w2"), UpdatedAt: "2026-11-15T09:00:00Z"},
		{ID: "t3", WorkspaceID: sp("w3"), UpdatedAt: "2026-11-15T11:00:00Z"},
		{ID: "t4", WorkspaceID: sp("w1"), UpdatedAt: "2026-11-15T12:00:00Z"},
		{ID: "t5", WorkspaceID: sp("p1"), UpdatedAt: "2026-11-15T13:00:00Z"},
	}
	a.current = "t1"
	if got := a.ux52Prev(); got != "w2" {
		t.Fatalf("from w1: %q, want w2 (same project, not its own)", got)
	}
	a.current = "t5"
	if got := a.ux52Prev(); got != "w1" {
		t.Fatalf("from p1: %q, want w1", got)
	}
	a.current = ""
	if got := a.ux52Prev(); got != "w1" {
		t.Fatalf("no chat open: %q, want the newest anywhere, w1", got)
	}

	// None to go to: the key says so.
	a.sb.workspaces = a.sb.workspaces[:2]
	a.current = "t1"
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	found := false
	for _, it := range a.toasts {
		found = found || strings.Contains(it.title, "No other worktree")
	}
	if !found && !a.w7SettingsAlive() {
		t.Fatalf("toasts %+v", a.toasts)
	}
}
