package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The spaces' order picked under More → Sort workspaces (Discord: -。-).
func TestHdsSortSpaces(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w1", Label: "web10"}, {ID: "w2", Label: "Api"}, {ID: "w3", Label: "web9", Also: []string{"w4"}}, {ID: "w5", Label: "docs"}},
		Panes: []herdr.Pane{
			{ID: "p1", WorkspaceID: "w1", Agent: "claude", AgentStatus: herdr.StatusWorking},
			{ID: "p2", WorkspaceID: "w2", Agent: "codex", AgentStatus: herdr.StatusIdle},
			{ID: "p3", WorkspaceID: "w4", Agent: "pi", AgentStatus: herdr.StatusBlocked}, // folded into web9
			{ID: "p4", WorkspaceID: "w5", AgentStatus: herdr.StatusBlocked},              // a shell, no agent
			{ID: "p5", WorkspaceID: "w2", Agent: "claude", AgentStatus: herdr.StatusDone},
		},
	}
	ids := func(by string) []string {
		var out []string
		for _, w := range hdsSortSpaces(snap, by) {
			out = append(out, w.ID)
		}
		return out
	}
	for _, c := range []struct {
		by   string
		want []string
	}{
		{hdsSortHerdr, []string{"w1", "w2", "w3", "w5"}},
		{hdsSortStatus, []string{"w3", "w2", "w1", "w5"}},
		{hdsSortName, []string{"w2", "w5", "w3", "w1"}},
		{"bogus", []string{"w1", "w2", "w3", "w5"}},
	} {
		if got := ids(c.by); !reflect.DeepEqual(got, c.want) {
			t.Errorf("sort %q = %v, want %v", c.by, got, c.want)
		}
	}
	if snap.Workspaces[0].ID != "w1" {
		t.Fatal("sorting reordered the snapshot itself")
	}
	if w := hdsWsSpaces(snap, hdsSortStatus); w[0] != nil || w[1].ID != "w3" {
		t.Fatalf("All must lead, then the sorted spaces: %v", w)
	}
}
