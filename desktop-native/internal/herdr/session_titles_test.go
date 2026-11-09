package herdr

import (
	"reflect"
	"testing"
)

func TestSessionTitles(t *testing.T) {
	tab := Tab{ID: "t1", WorkspaceID: "w", Number: 96, Label: "96"}
	s := Snapshot{
		Tabs: []Tab{tab},
		Panes: []Pane{
			{ID: "p0", TabID: "t1", Title: "zsh"},
			{ID: "p1", TabID: "t1", Agent: "claude", Title: "✳ Fix the rename dialog"},
			{ID: "p2", TabID: "t1", Agent: "pi", Title: "π - alma"},
			{ID: "p3", TabID: "t1", Agent: "codex", Title: "Fix the rename dialog"},
			{ID: "p4", TabID: "t1", Title: "96"},
			{ID: "p5", TabID: "t1", Title: "Claude Code"},
			{ID: "p6", TabID: "t1", Title: "Port the server"},
			{ID: "x", TabID: "other", Title: "Elsewhere"},
		},
	}
	got := SessionTitles(s, tab)
	want := []string{"Fix the rename dialog", "Port the server"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SessionTitles = %q, want %q", got, want)
	}
}
