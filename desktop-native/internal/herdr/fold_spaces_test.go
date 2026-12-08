package herdr

import (
	"reflect"
	"testing"
)

// The old herdr's workspace and Herdr Core's of one name show as one while
// the chats move, and so do the copies an early move made in Herdr Core.
func TestFoldSpaces(t *testing.T) {
	snap := ParseSnapshot(map[string]any{
		"workspaces": []any{
			map[string]any{"workspace_id": "w2", "label": "alma", "tab_count": 5.0},
			map[string]any{"workspace_id": "w3", "label": "solo", "tab_count": 1.0},
			map[string]any{"workspace_id": "w4", "label": "solo", "tab_count": 1.0},
			map[string]any{"workspace_id": "hc:a", "label": "magpie", "tab_count": 1.0},
			map[string]any{"workspace_id": "hc:b", "label": "alma", "tab_count": 39.0},
			map[string]any{"workspace_id": "hc:c", "label": "magpie", "tab_count": 23.0},
			map[string]any{"workspace_id": "hc:d", "label": "alma", "tab_count": 1.0},
		},
		"tabs": []any{
			map[string]any{"tab_id": "w2:t1", "workspace_id": "w2"},
			map[string]any{"tab_id": "hc:t1", "workspace_id": "hc:b"},
			map[string]any{"tab_id": "hc:t2", "workspace_id": "hc:d"},
		},
		"panes": []any{
			map[string]any{"pane_id": "w2:p1", "tab_id": "w2:t1", "workspace_id": "w2"},
			map[string]any{"pane_id": "hc:p1", "tab_id": "hc:t1", "workspace_id": "hc:b"},
			map[string]any{"pane_id": "hc:p2", "tab_id": "hc:t2", "workspace_id": "hc:d"},
		},
	})
	want := []Workspace{
		{ID: "hc:b", Label: "alma", TabCount: 45, Also: []string{"w2", "hc:d"}},
		{ID: "w3", Label: "solo", TabCount: 1},
		{ID: "w4", Label: "solo", TabCount: 1}, // the old herdr's own, as before
		{ID: "hc:c", Label: "magpie", TabCount: 24, Also: []string{"hc:a"}},
	}
	if !reflect.DeepEqual(snap.Workspaces, want) {
		t.Fatalf("workspaces = %+v", snap.Workspaces)
	}
	if w := snap.FindWorkspace("w2"); w == nil || w.ID != "hc:b" {
		t.Fatalf("w2 is under %+v", w)
	}
	var got []string
	for _, cv := range Conversations(snap, nil, "hc:b") {
		got = append(got, cv.Tab.ID)
	}
	if !reflect.DeepEqual(got, []string{"w2:t1", "hc:t1", "hc:t2"}) {
		t.Fatalf("alma's chats = %v", got)
	}
	if n := len(snap.SpaceTabs(snap.Workspaces[0])); n != 3 {
		t.Fatalf("alma's tabs = %d", n)
	}
}

// Another machine's project of the same name stays its own, named with the
// machine (Discord: yuan2514).
func TestFoldSpacesKeepsMachines(t *testing.T) {
	snap := ParseSnapshot(map[string]any{
		"workspaces": []any{
			map[string]any{"workspace_id": "hc:a", "label": "app", "tab_count": 2.0},
			map[string]any{"workspace_id": "hc:b", "label": "app", "tab_count": 1.0, "machine": "mac2"},
			map[string]any{"workspace_id": "hc:c", "label": "app", "tab_count": 3.0, "machine": "mac2"},
		},
	})
	want := []Workspace{
		{ID: "hc:a", Label: "app", TabCount: 2},
		{ID: "hc:c", Label: "app", TabCount: 4, Also: []string{"hc:b"}, Machine: "mac2"},
	}
	if !reflect.DeepEqual(snap.Workspaces, want) {
		t.Fatalf("workspaces = %+v", snap.Workspaces)
	}
	if got := snap.Workspaces[1].Title(); got != "app · mac2" {
		t.Errorf("title = %q", got)
	}
	if got := snap.Workspaces[0].Title(); got != "app" {
		t.Errorf("title = %q", got)
	}
}
