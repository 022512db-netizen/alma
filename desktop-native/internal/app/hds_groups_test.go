package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdsGroupUnitsCoalesceAtHighestMember(t *testing.T) {
	mk := func(tabID, title string, ts int64) hdsUnit {
		return hdsUnit{Lead: herdr.Conversation{
			Tab:   herdr.Tab{ID: tabID, WorkspaceID: "w1"},
			Pane:  herdr.Pane{ID: tabID + ":p1", TabID: tabID, WorkspaceID: "w1"},
			Title: title,
			Time:  ts,
		}}
	}
	units := []hdsUnit{
		mk("t1", "Solo Top", 500),
		mk("t2", "Group Member 1", 400),
		mk("t3", "Solo Mid", 300),
		mk("t4", "Group Member 2", 200),
		mk("t5", "Group Member 3", 100),
	}
	groups := map[string]herdr.ThreadGroup{
		"t2": {ID: "grp_mu", Name: "Mu Docs"},
		"t4": {ID: "grp_mu", Name: "Mu Docs"},
		"t5": {ID: "grp_mu", Name: "Mu Docs"},
	}

	blocks := hdsGroupUnits(units, groups)
	if len(blocks) != 3 {
		t.Fatalf("blocks len = %d, want 3", len(blocks))
	}
	if blocks[0].Group != nil || blocks[0].Units[0].Lead.Tab.ID != "t1" {
		t.Fatalf("block 0 = %+v", blocks[0])
	}
	if blocks[1].Group == nil || blocks[1].Group.ID != "grp_mu" || len(blocks[1].Units) != 3 {
		t.Fatalf("block 1 = %+v", blocks[1])
	}
	if blocks[1].Units[0].Lead.Tab.ID != "t2" || blocks[1].Units[1].Lead.Tab.ID != "t4" || blocks[1].Units[2].Lead.Tab.ID != "t5" {
		t.Fatalf("block 1 member order = %+v", blocks[1].Units)
	}
	if blocks[2].Group != nil || blocks[2].Units[0].Lead.Tab.ID != "t3" {
		t.Fatalf("block 2 = %+v", blocks[2])
	}
}

func TestHdsSectionsGroupedAndTimeCohesion(t *testing.T) {
	a := &App{}
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.Local)
	todayMs := now.Add(-10 * time.Minute).UnixMilli()
	yesterdayMs := now.Add(-26 * time.Hour).UnixMilli()

	cvWork := herdr.Conversation{
		Tab:  herdr.Tab{ID: "t1", WorkspaceID: "w1"},
		Pane: herdr.Pane{ID: "p1", TabID: "t1", WorkspaceID: "w1", Agent: "codex", AgentStatus: herdr.StatusWorking},
		Time: todayMs,
	}
	cvIdleMember := herdr.Conversation{
		Tab:  herdr.Tab{ID: "t2", WorkspaceID: "w2"},
		Pane: herdr.Pane{ID: "p2", TabID: "t2", WorkspaceID: "w2", Agent: "codex", AgentStatus: herdr.StatusIdle},
		Time: yesterdayMs,
	}
	cvSolo := herdr.Conversation{
		Tab:  herdr.Tab{ID: "t3", WorkspaceID: "w1"},
		Pane: herdr.Pane{ID: "p3", TabID: "t3", WorkspaceID: "w1", Agent: "claude", AgentStatus: herdr.StatusIdle},
		Time: yesterdayMs,
	}
	groups := map[string]herdr.ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Docs"},
		"t2": {ID: "grp_mu", Name: "Mu Docs"},
	}

	// Working cohesion: idle member t2 joins working member t1 in Working section.
	working, settled := a.hdsSectionsGrouped([]herdr.Conversation{cvWork, cvIdleMember, cvSolo}, nil, "", groups)
	if len(working) != 2 || len(settled) != 1 {
		t.Fatalf("working=%d settled=%d, want 2 and 1", len(working), len(settled))
	}

	// Settled time-bucket cohesion: once t1 finishes, both t1 (today) and t2 (yesterday) land in Today together,
	// while ungrouped t3 stays in Yesterday.
	cvDone := cvWork
	cvDone.Pane.AgentStatus = herdr.StatusIdle
	buckets := hdsByTimeGrouped([]herdr.Conversation{cvDone, cvIdleMember, cvSolo}, groups, now)
	if len(buckets[hdsTToday]) != 2 || len(buckets[hdsTYesterday]) != 1 {
		t.Fatalf("today=%d yesterday=%d, want 2 and 1", len(buckets[hdsTToday]), len(buckets[hdsTYesterday]))
	}

	// Workspace difference summary detects mixed workspaces.
	snap := herdr.Snapshot{Workspaces: []herdr.Workspace{
		{ID: "w1", Label: "Alma"},
		{ID: "w2", Label: "Herdr"},
	}}
	_, multi := hdsGroupWorkspaceSummary(snap, []hdsUnit{{Lead: cvDone}, {Lead: cvIdleMember}})
	if !multi {
		t.Fatal("expected multi-workspace group to report multi=true")
	}
	single, multi2 := hdsGroupWorkspaceSummary(snap, []hdsUnit{{Lead: cvDone}, {Lead: cvSolo}})
	if multi2 || single == nil || single.ID != "w1" {
		t.Fatalf("expected single workspace w1, got single=%v multi=%v", single, multi2)
	}
}
