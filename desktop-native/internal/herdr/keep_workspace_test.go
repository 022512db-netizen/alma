package herdr

import "testing"

// Closing a workspace's last tab leaves a terminal in its folder, so the
// workspace stays (Discord: INNOKSADK); a workspace with another tab is
// left alone.
func TestKeepWorkspaceParams(t *testing.T) {
	snap := Snapshot{
		Tabs: []Tab{{ID: "t1", WorkspaceID: "w1"}, {ID: "t2", WorkspaceID: "w2"}, {ID: "t3", WorkspaceID: "w2"}},
		Panes: []Pane{
			{ID: "p1", TabID: "t1", WorkspaceID: "w1", Cwd: "/src/app"},
			{ID: "p2", TabID: "t2", WorkspaceID: "w2", Cwd: "/src/b"},
			{ID: "p3", TabID: "t3", WorkspaceID: "w2", Cwd: "/src/b"},
		},
	}
	got := KeepWorkspaceParams(snap, Tab{ID: "t1"})
	if got == nil || got["workspace_id"] != "w1" || got["cwd"] != "/src/app" || got["focus"] != false {
		t.Fatalf("last tab: %v", got)
	}
	if got := KeepWorkspaceParams(snap, Tab{ID: "t2", WorkspaceID: "w2"}); got != nil {
		t.Fatalf("a workspace with another tab: %v", got)
	}
	if got := KeepWorkspaceParams(snap, Tab{ID: "nope"}); got != nil {
		t.Fatalf("an unknown tab: %v", got)
	}
}
