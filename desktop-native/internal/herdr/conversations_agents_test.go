package herdr

import "testing"

// A tab where one agent opened another in a split (Claude Code starting
// Antigravity through herdr) lists both: herdr's own sidebar shows each
// agent, and the second one went missing from Alma's (Discord: hanslin1666).
func TestConversationsListEveryAgentInATab(t *testing.T) {
	s := Snapshot{
		Workspaces: []Workspace{{ID: "w1", Label: "alma"}},
		Tabs: []Tab{
			{ID: "t1", WorkspaceID: "w1", Number: 1, Label: "orchestrate"},
			{ID: "t2", WorkspaceID: "w1", Number: 2},
		},
		Panes: []Pane{
			{ID: "p0", TabID: "t1", WorkspaceID: "w1", Title: "zsh"},
			{ID: "p1", TabID: "t1", WorkspaceID: "w1", Agent: "claude", AgentStatus: StatusWorking, Title: "✳ Orchestrate"},
			{ID: "p2", TabID: "t1", WorkspaceID: "w1", Agent: "antigravity", AgentStatus: StatusBlocked, Title: "Port the parser"},
			{ID: "p3", TabID: "t2", WorkspaceID: "w1", Title: "zsh"},
		},
	}
	list := Conversations(s, nil, "")
	if len(list) != 3 {
		t.Fatalf("got %d conversations, want 3: %+v", len(list), list)
	}
	want := []struct{ row, pane, title string }{
		{"t1", "p1", "orchestrate"},
		{"t1/p2", "p2", "Port the parser"},
		{"t2", "p3", "Tab 2"},
	}
	seen := map[string]bool{}
	for i, w := range want {
		cv := list[i]
		if cv.RowID() != w.row || cv.Pane.ID != w.pane || cv.Title != w.title {
			t.Errorf("row %d = %q pane %q title %q, want %q %q %q", i, cv.RowID(), cv.Pane.ID, cv.Title, w.row, w.pane, w.title)
		}
		if seen[cv.RowID()] {
			t.Errorf("row id %q twice", cv.RowID())
		}
		seen[cv.RowID()] = true
	}
	if list[1].Tab.ID != "t1" {
		t.Errorf("the second agent's tab = %q", list[1].Tab.ID)
	}
	for pane, row := range map[string]string{"p0": "t1", "p1": "t1", "p2": "t1/p2", "p3": "t2", "gone": ""} {
		if got := ConversationRowID(s, pane); got != row {
			t.Errorf("ConversationRowID(%s) = %q, want %q", pane, got, row)
		}
	}
	if only := Conversations(s, nil, "w2"); len(only) != 0 {
		t.Errorf("another project's conversations: %+v", only)
	}
	// A row built without a key (the tab's only one) is the tab.
	if (Conversation{Tab: Tab{ID: "t9"}}).RowID() != "t9" {
		t.Error("RowID without a key")
	}
}
