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

// A workspace's configured root folder wins over a live child process's
// transient cwd for new tabs, keep-workspace tabs, and folded spaces; legacy
// snapshots without a workspace folder still fall back to pane cwd
// (Discord: humorce).
func TestWorkspaceFolderAnchoredOverPaneCwd(t *testing.T) {
	snap := ParseSnapshotJSON([]byte(`{
		"workspaces": [
			{"workspace_id": "hc:sp1", "label": "project", "folder": "/Users/me/project", "tab_count": 1},
			{"workspace_id": "w-legacy", "label": "legacy", "tab_count": 1},
			{"workspace_id": "w-wt", "label": "wt", "worktree": {"checkout_path": "/Users/me/wt"}, "tab_count": 1}
		],
		"tabs": [
			{"tab_id": "hc:t1", "workspace_id": "hc:sp1", "number": 1},
			{"tab_id": "t-leg", "workspace_id": "w-legacy", "number": 1},
			{"tab_id": "t-wt", "workspace_id": "w-wt", "number": 1}
		],
		"panes": [
			{"pane_id": "hc:p1", "tab_id": "hc:t1", "workspace_id": "hc:sp1", "cwd": "/Users/me/project/output"},
			{"pane_id": "p-leg", "tab_id": "t-leg", "workspace_id": "w-legacy", "cwd": "/Users/me/legacy"},
			{"pane_id": "p-wt", "tab_id": "t-wt", "workspace_id": "w-wt", "cwd": "/Users/me/wt/sub"}
		]
	}`))
	sp1 := snap.FindWorkspace("hc:sp1")
	if sp1 == nil || sp1.Folder != "/Users/me/project" {
		t.Fatalf("parsed folder: %+v", sp1)
	}
	if got := snap.WorkspaceFolder(*sp1); got != "/Users/me/project" {
		t.Fatalf("WorkspaceFolder(sp1) = %q, want /Users/me/project", got)
	}
	if keep := KeepWorkspaceParams(snap, Tab{ID: "hc:t1", WorkspaceID: "hc:sp1"}); keep == nil || keep["cwd"] != "/Users/me/project" {
		t.Fatalf("KeepWorkspaceParams(sp1) = %v, want cwd=/Users/me/project", keep)
	}
	leg := snap.FindWorkspace("w-legacy")
	if leg == nil || snap.WorkspaceFolder(*leg) != "/Users/me/legacy" {
		t.Fatalf("legacy fallback: %+v -> %q", leg, snap.WorkspaceFolder(*leg))
	}
	wt := snap.FindWorkspace("w-wt")
	if wt == nil || snap.WorkspaceFolder(*wt) != "/Users/me/wt" {
		t.Fatalf("worktree fallback: %+v -> %q", wt, snap.WorkspaceFolder(*wt))
	}

	// Explicitly updating the workspace's configured folder updates WorkspaceFolder
	// and KeepWorkspaceParams even while the pane's live cwd remains drifted.
	edited := ParseSnapshotJSON([]byte(`{
		"workspaces": [
			{"workspace_id": "hc:sp1", "label": "project-v2", "folder": "/Users/me/project-v2", "tab_count": 1}
		],
		"tabs": [
			{"tab_id": "hc:t1", "workspace_id": "hc:sp1", "number": 1}
		],
		"panes": [
			{"pane_id": "hc:p1", "tab_id": "hc:t1", "workspace_id": "hc:sp1", "cwd": "/Users/me/project/output"}
		]
	}`))
	sp1Edited := edited.FindWorkspace("hc:sp1")
	if sp1Edited == nil || sp1Edited.Folder != "/Users/me/project-v2" {
		t.Fatalf("edited folder: %+v", sp1Edited)
	}
	if got := edited.WorkspaceFolder(*sp1Edited); got != "/Users/me/project-v2" {
		t.Fatalf("WorkspaceFolder(edited) = %q, want /Users/me/project-v2", got)
	}
	if keep := KeepWorkspaceParams(edited, Tab{ID: "hc:t1", WorkspaceID: "hc:sp1"}); keep == nil || keep["cwd"] != "/Users/me/project-v2" {
		t.Fatalf("KeepWorkspaceParams(edited) = %v, want cwd=/Users/me/project-v2", keep)
	}
}

// Only closing a chat keeps its workspace: closing the terminal that kept
// it (or any tab with no agent) doesn't open another one (Discord:
// xiaoyumuxi).
func TestTabRunsAgent(t *testing.T) {
	snap := Snapshot{
		Tabs: []Tab{{ID: "t1", WorkspaceID: "w1"}, {ID: "t2", WorkspaceID: "w2"}},
		Panes: []Pane{
			{ID: "p1", TabID: "t1", WorkspaceID: "w1", Agent: "claude"},
			{ID: "p2", TabID: "t2", WorkspaceID: "w2"},
		},
	}
	if !TabRunsAgent(snap, "t1") {
		t.Fatal("a chat's tab")
	}
	if TabRunsAgent(snap, "t2") || TabRunsAgent(snap, "nope") {
		t.Fatal("a terminal's tab")
	}
}
