package herdr

import "testing"

// A pane's last_active (ms) is read, and a chat's time is the later of
// it and what this side saw move; an older server sends none.
func TestLastActiveParsed(t *testing.T) {
	s := ParseSnapshotJSON([]byte(`{"version":"1",
		"workspaces":[{"workspace_id":"w1","label":"alma"}],
		"tabs":[{"tab_id":"t1","workspace_id":"w1","number":1,"label":"146"},{"tab_id":"t2","workspace_id":"w1","number":2,"label":"Release"}],
		"panes":[
			{"pane_id":"p1","tab_id":"t1","workspace_id":"w1","agent":"claude","agent_status":"idle","turn_title":"Fix the scrubber","last_active":1795700000000},
			{"pane_id":"p2","tab_id":"t2","workspace_id":"w1","agent":"claude","agent_status":"idle","turn_title":"Draft notes"}]}`))
	if got := s.Panes[0].LastActive; got != 1795700000000 {
		t.Fatalf("LastActive = %d", got)
	}
	if s.Panes[1].LastActive != 0 {
		t.Fatalf("no last_active read as %d", s.Panes[1].LastActive)
	}
	act := ActivityState{Times: map[string]int64{"p1": 1795600000000, "p2": 1795650000000}}
	byTab := map[string]Conversation{}
	for _, cv := range Conversations(s, &act, "") {
		byTab[cv.Tab.ID] = cv
	}
	if cv := byTab["t1"]; cv.Time != 1795700000000 {
		t.Fatalf("t1 time %d, want the server's", cv.Time)
	}
	if cv := byTab["t2"]; cv.Time != 1795650000000 {
		t.Fatalf("t2 time %d, want the seen one", cv.Time)
	}
	// A tab named by its number takes the turn's title, which then is no
	// subtitle; a named tab keeps its name and the turn under it.
	if cv := byTab["t1"]; cv.Title != "Fix the scrubber" || LatestTask(cv.Pane, cv.Title) != "" {
		t.Fatalf("t1 %q / %q", cv.Title, LatestTask(cv.Pane, cv.Title))
	}
	if cv := byTab["t2"]; cv.Title != "Release" || LatestTask(cv.Pane, cv.Title) != "Draft notes" {
		t.Fatalf("t2 %q / %q", cv.Title, LatestTask(cv.Pane, cv.Title))
	}
}
