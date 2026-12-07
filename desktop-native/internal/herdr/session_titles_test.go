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

func TestSessionTitlesIncludesTurnTitle(t *testing.T) {
	tab := Tab{ID: "t1", WorkspaceID: "w", Number: 159}
	s := Snapshot{
		Tabs: []Tab{tab},
		Panes: []Pane{
			{ID: "p1", TabID: "t1", Agent: "pi", Title: "π - alma", TurnTitle: "恢复重命名名称建议"},
			{ID: "p2", TabID: "t1", Agent: "agy", Title: "agy", TurnTitle: "整理发布脚本"},
			{ID: "p3", TabID: "t1", Agent: "claude", Title: "✳ Lead mode is on for this conversation…", TurnTitle: "修复更新下载"},
			{ID: "p4", TabID: "t1", Agent: "claude", Title: "✳ Toggle 绿色配色统一", TurnTitle: "统一两个 toggle 的绿色"},
			{ID: "p5", TabID: "t1", Agent: "claude", Title: "Same title", TurnTitle: "Same title"},
			{ID: "p6", TabID: "t1", Agent: "pi", Title: "π - alma", TurnTitle: "Lead mode is off for this conversation"},
		},
	}
	got := SessionTitles(s, tab)
	want := []string{
		"恢复重命名名称建议",
		"整理发布脚本",
		"修复更新下载",
		"Toggle 绿色配色统一",
		"统一两个 toggle 的绿色",
		"Same title",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SessionTitles = %q, want %q", got, want)
	}

	named := Tab{ID: "t2", WorkspaceID: "w", Number: 160, Label: " 恢复重命名名称建议 "}
	s2 := Snapshot{
		Tabs:  []Tab{named},
		Panes: []Pane{{ID: "p1", TabID: "t2", Agent: "pi", Title: "π - alma", TurnTitle: "恢复重命名名称建议"}},
	}
	if got := SessionTitles(s2, named); len(got) != 0 {
		t.Fatalf("named tab matched own label: %q", got)
	}
}
