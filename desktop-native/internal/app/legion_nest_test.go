package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Discord: 毛丁 — Legion commander folds all squad members inside it in a
// two-level tree: Commander → Level 1 (Engineer / Scout / Reviewer) → Level 2
// (each agent's sub-sessions, including both Alma threads and Herdr panes,
// plus any forks under them).
func TestLegionNestTwoLevelAlmaSidebar(t *testing.T) {
	i18n.SetLanguage("en")
	a := New()
	a.threadsReady = true
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	a.threads = []api.Thread{
		{ID: "b2", Title: "Bolt: fix tests", UpdatedAt: at(0)},
		{ID: "o1", Title: "Other chat", UpdatedAt: at(time.Minute)},
		{ID: "cmd1", Title: "alma: ship feature", UpdatedAt: at(2 * time.Minute)},
		{ID: "b1", Title: "Bolt: implement login", UpdatedAt: at(3 * time.Minute)},
		{ID: "v1", Title: "Vex: review auth", UpdatedAt: at(4 * time.Minute)},
		{ID: "v1f", Title: "Branch of Vex review", UpdatedAt: at(5 * time.Minute), Metadata: []byte(`{"branchOf":"v1"}`)},
	}
	h := a.leadHub()
	h.allAt = time.Now()
	h.all = map[string]api.LeadSummary{
		"alma:cmd1": {
			Ref:    "alma:cmd1",
			Title:  "alma: ship feature",
			Active: true,
			Counts: api.LeadCounts{Total: 4, Working: 1, Done: 3},
			Children: []string{
				"alma:b1",
				"alma:b2",
				"herdr:p_cleo",
				"alma:v1",
			},
			ChildItems: []api.LeadSummaryChild{
				{Ref: "alma:b1", N: 1, Agent: "alma", Kind: "alma", Title: "Bolt: implement login", State: "done", Open: api.LeadOpen{ThreadID: "b1"}},
				{Ref: "alma:b2", N: 2, Agent: "alma", Kind: "alma", Title: "Bolt: fix tests", State: "working", Open: api.LeadOpen{ThreadID: "b2"}},
				{Ref: "herdr:p_cleo", N: 3, Agent: "claude", Kind: "herdr", Title: "Cleo: scout codebase", State: "done", Open: api.LeadOpen{Pane: "p_cleo"}},
				{Ref: "alma:v1", N: 4, Agent: "alma", Kind: "alma", Title: "Vex: review auth", State: "done", Open: api.LeadOpen{ThreadID: "v1"}},
			},
		},
	}
	h.legionOps = map[string]api.LegionOp{
		"alma:cmd1": {
			ID:    "op1",
			Lead:  "alma:cmd1",
			State: "active",
			Task:  "ship feature",
			Members: []api.LegionMember{
				{Callsign: "bolt", Role: "eng", Agent: "alma", Ref: "alma:b2", State: "working"},
				{Callsign: "cleo", Role: "sco", Agent: "claude", Ref: "herdr:p_cleo", State: "done"},
				{Callsign: "vex", Role: "rev", Agent: "alma", Ref: "alma:v1", State: "done"},
			},
		},
	}
	h.allVer++

	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	side := func(s string) (ui.Rect, bool) {
		var best ui.Rect
		ok := false
		for _, r := range tt.FindAll(s) {
			if r.X < a.sb.width && (!ok || r.X > best.X) {
				best, ok = r, true
			}
		}
		return best, ok
	}

	// 1. Default state: Commander starts folded; no member or sub-session leaks at top level.
	frames(4)
	if _, ok := side("alma: ship feature"); !ok {
		t.Fatalf("commander not visible: %q", tt.Texts())
	}
	if _, ok := side("Other chat"); !ok {
		t.Fatalf("unrelated chat not visible: %q", tt.Texts())
	}
	for _, hidden := range []string{"Bolt", "Cleo", "Vex", "Bolt: implement login", "Bolt: fix tests", "Cleo: scout codebase", "Vex: review auth", "Branch of Vex review"} {
		if _, ok := side(hidden); ok {
			t.Fatalf("%q leaked while commander is folded", hidden)
		}
	}

	// 2. Expand Level 0 (Commander) → Level 1 shows squad agents (Bolt, Cleo, Vex),
	//    while Level 2 sub-sessions stay folded.
	chev, ok := tt.Find("Show squad agents")
	if !ok {
		t.Fatalf("no commander fold chevron: %q", tt.Texts())
	}
	tt.ClickAt(chev.X+chev.W/2, chev.Y+chev.H/2)
	frames(6)
	if a.current != "" {
		t.Fatalf("clicking commander chevron opened thread %q", a.current)
	}
	for _, ag := range []string{"Bolt", "Cleo", "Vex"} {
		if _, ok := side(ag); !ok {
			t.Fatalf("Level 1 agent %q missing after expanding commander: %q", ag, tt.Texts())
		}
	}
	for _, hidden := range []string{"Bolt: implement login", "Bolt: fix tests", "Cleo: scout codebase", "Vex: review auth"} {
		if _, ok := side(hidden); ok {
			t.Fatalf("Level 2 session %q should stay folded before expanding its agent", hidden)
		}
	}

	// 3. Expand Level 1 (Bolt) → Level 2 reveals both of Bolt's sub-sessions,
	//    indented deeper than Bolt; Vex's sessions remain folded.
	boltRow, ok := side("Bolt")
	if !ok {
		t.Fatal("Bolt row disappeared")
	}
	tt.ClickAt(boltRow.X+boltRow.W/2, boltRow.Y+boltRow.H/2)
	frames(6)
	cmdr, _ := side("alma: ship feature")
	b1r, ok1 := side("Bolt: implement login")
	b2r, ok2 := side("Bolt: fix tests")
	if !ok1 || !ok2 {
		t.Fatalf("Bolt sub-sessions missing: ok1=%v ok2=%v texts=%q", ok1, ok2, tt.Texts())
	}
	if d := b1r.X - boltRow.X; d < -2 || d > 2 || b1r.X <= cmdr.X+20 {
		t.Fatalf("Level 2 Alma sub-session not aligned under Level 1 Bolt past Commander: b1=%.1f bolt=%.1f cmd=%.1f", b1r.X, boltRow.X, cmdr.X)
	}
	if d := b2r.X - boltRow.X; d < -2 || d > 2 {
		t.Fatalf("Level 2 b2 not aligned under Level 1 Bolt: b2=%.1f bolt=%.1f", b2r.X, boltRow.X)
	}
	if _, ok := side("Vex: review auth"); ok {
		t.Fatal("Vex session should still be folded while only Bolt is open")
	}

	// 4. Expand Cleo (Herdr member) → shows its Herdr session right in Alma sidebar,
	//    aligned on the same Level-2 title column as Alma sub-sessions.
	cleoRow, ok := side("Cleo")
	if !ok {
		t.Fatal("Cleo row missing")
	}
	tt.ClickAt(cleoRow.X+cleoRow.W/2, cleoRow.Y+cleoRow.H/2)
	frames(6)
	cleoSess, ok := side("Cleo: scout codebase")
	if !ok {
		t.Fatalf("Herdr member session missing under Cleo: %q", tt.Texts())
	}
	if d := cleoSess.X - cleoRow.X; d < -2 || d > 2 {
		t.Fatalf("Level 2 Herdr session not aligned under Level 1 Cleo: sess=%.1f cleo=%.1f", cleoSess.X, cleoRow.X)
	}

	// 5. Expand Vex → shows Vex session and its forked sub-thread.
	vexRow, ok := side("Vex")
	if !ok {
		t.Fatal("Vex row missing")
	}
	tt.ClickAt(vexRow.X+vexRow.W/2, vexRow.Y+vexRow.H/2)
	frames(6)
	if _, ok := side("Vex: review auth"); !ok {
		t.Fatalf("Vex session missing: %q", tt.Texts())
	}
	if _, ok := side("Branch of Vex review"); !ok {
		t.Fatalf("Vex forked sub-session missing: %q", tt.Texts())
	}

	// 6. Collapse commander & agents, then open b2: auto-reveals ONLY path Commander → Bolt → b2.
	h.nest.folded = nil
	a.current = "b2"
	a.sbTouch()
	frames(4)
	if _, ok := side("Bolt"); !ok {
		t.Fatal("active member Bolt not revealed under folded commander")
	}
	if _, ok := side("Bolt: fix tests"); !ok {
		t.Fatal("active session b2 not revealed under folded Bolt")
	}
	if _, ok := side("Bolt: implement login"); ok {
		t.Fatal("inactive sibling session b1 should stay hidden when Bolt is folded")
	}
	if _, ok := side("Vex"); ok {
		t.Fatal("inactive agent Vex should stay hidden when commander is folded")
	}
}

// A working Legion member must stay united with its commander across inboxSplit
// instead of tearing off into a standalone row in Working.
func TestLegionNestInboxCohesion(t *testing.T) {
	defer func() { inbox = inboxState{} }()
	inbox = inboxState{read: true, open: true}
	a := New()
	a.threadsReady = true
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = []api.Thread{
		{ID: "cmd1", Title: "Commander", UpdatedAt: now},
		{ID: "b1", Title: "Bolt: build", UpdatedAt: now},
		{ID: "o1", Title: "Other", UpdatedAt: now},
	}
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{
		"alma:cmd1": {Ref: "alma:cmd1", Active: true, Children: []string{"alma:b1"}},
	}
	h.legionOps = map[string]api.LegionOp{
		"alma:cmd1": {
			ID: "op1", Lead: "alma:cmd1", State: "active",
			Members: []api.LegionMember{{Callsign: "bolt", Role: "eng", Agent: "alma", Ref: "alma:b1", State: "working"}},
		},
	}
	h.allVer++
	// Bolt is working while Commander is idle; user is looking at Other.
	a.generating["b1"] = true
	a.current = "o1"

	work, rest := a.inboxSplit([]int{0, 1, 2})
	if len(work) != 2 || len(rest) != 1 || a.threads[rest[0]].ID != "o1" {
		t.Fatalf("working member split from commander: work=%v rest=%v", work, rest)
	}
	// When Commander itself is open and inbox is closed, the whole squad stays in rest.
	inbox.open = false
	a.current = "cmd1"
	work, rest = a.inboxSplit([]int{0, 1, 2})
	if len(work) != 0 || len(rest) != 3 {
		t.Fatalf("open commander's squad split into Working: work=%v rest=%v", work, rest)
	}
}

// In Projects mode, a Legion member whose WorkspaceID is nil or different from
// its commander must still stay inside the commander's project group.
func TestLegionNestProjectsWorkspaceCohesion(t *testing.T) {
	a := New()
	a.threadsReady = true
	now := time.Now().UTC().Format(time.RFC3339)
	ws1, ws2 := "ws1", "ws2"
	a.sbInit()
	a.sb.workspaces = []api.Workspace{
		{ID: ws1, Name: "Project Alpha"},
		{ID: ws2, Name: "Project Beta"},
	}
	a.threads = []api.Thread{
		{ID: "cmd1", Title: "Alpha: deploy", WorkspaceID: &ws1, UpdatedAt: now},
		{ID: "b1", Title: "Bolt: fix", WorkspaceID: nil, UpdatedAt: now},
		{ID: "v1", Title: "Vex: review", WorkspaceID: &ws2, UpdatedAt: now},
	}
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{
		"alma:cmd1": {Ref: "alma:cmd1", Active: true, Children: []string{"alma:b1", "alma:v1"}},
	}
	h.legionOps = map[string]api.LegionOp{
		"alma:cmd1": {
			ID: "op1", Lead: "alma:cmd1", State: "active",
			Members: []api.LegionMember{
				{Callsign: "bolt", Role: "eng", Agent: "alma", Ref: "alma:b1"},
				{Callsign: "vex", Role: "rev", Agent: "alma", Ref: "alma:v1"},
			},
		},
	}
	h.allVer++
	a.sbProjBuild()

	for _, g := range a.sb.proj.groups {
		switch g.id {
		case ws1:
			if len(g.threads) != 3 {
				t.Fatalf("ws1 threads = %d, want 3 (cmd1 + b1 + v1)", len(g.threads))
			}
		case ws2:
			if len(g.threads) != 0 {
				t.Fatalf("ws2 leaked member threads: %v", g.threads)
			}
		case sbUncat:
			t.Fatalf("Uncategorized group should not exist; b1 leaked: %v", g.threads)
		}
	}
	// With commander folded by default, only cmd1 is emitted inside ws1 (no loose b1/v1 rows).
	rowCount := 0
	for _, it := range a.sb.projItems {
		if it.kind == sbPKRow {
			rowCount++
			if a.threads[it.ti].ID != "cmd1" {
				t.Fatalf("unexpected visible thread row %q while folded", a.threads[it.ti].ID)
			}
		}
	}
	if rowCount != 1 {
		t.Fatalf("visible row count = %d, want 1 (cmd1 only)", rowCount)
	}
}

// When the Legion commander is a Herdr agent (e.g. Claude Code) and a member
// uses Alma threads, those Alma threads fold under a virtual Commander row in
// Alma's sidebar instead of scattering at top level.
func TestLegionNestHerdrCmdWithAlmaMembers(t *testing.T) {
	a := New()
	a.threadsReady = true
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = []api.Thread{
		{ID: "b1", Title: "Bolt: part one", UpdatedAt: now},
		{ID: "b2", Title: "Bolt: part two", UpdatedAt: now},
		{ID: "o1", Title: "Plain chat", UpdatedAt: now},
	}
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{
		"herdr:p_cmd": {
			Ref:      "herdr:p_cmd",
			Title:    "Claude Commander",
			Active:   true,
			Children: []string{"alma:b1", "alma:b2"},
			ChildItems: []api.LeadSummaryChild{
				{Ref: "alma:b1", N: 1, Agent: "alma", Kind: "alma", Title: "Bolt: part one", State: "done"},
				{Ref: "alma:b2", N: 2, Agent: "alma", Kind: "alma", Title: "Bolt: part two", State: "done"},
			},
		},
	}
	h.legionOps = map[string]api.LegionOp{
		"herdr:p_cmd": {
			ID: "op2", Lead: "herdr:p_cmd", State: "active", Task: "build feature",
			Members: []api.LegionMember{
				{Callsign: "bolt", Role: "eng", Agent: "alma", Ref: "alma:b2", State: "done"},
			},
		},
	}
	h.allVer++

	// Default folded: only virtual commander + Plain chat.
	flat := a.sbExpandTree([]int{0, 1, 2}, true, true)
	if len(flat) != 2 || flat[0].kind != lgFlatCmd || flat[1].kind != lgFlatThread || a.threads[flat[1].rowIdx].ID != "o1" {
		t.Fatalf("folded herdr-cmd flat = %+v", flat)
	}
	// Expand Commander → Level 1 Bolt appears, Level 2 still folded.
	a.lgToggleFold(flat[0].tree.FoldKey, true)
	flat = a.sbExpandTree([]int{0, 1, 2}, true, true)
	if len(flat) != 3 || flat[0].kind != lgFlatCmd || flat[1].kind != lgFlatAgent || flat[1].agent.Callsign != "bolt" {
		t.Fatalf("expanded commander flat = %+v", flat)
	}
	// Expand Bolt → Level 2 b1 & b2 appear aligned under Bolt's label (depth 3).
	a.lgToggleFold(flat[1].agent.Key, true)
	flat = a.sbExpandTree([]int{0, 1, 2}, true, true)
	if len(flat) != 5 || flat[2].kind != lgFlatThread || flat[2].depth != 3 || flat[3].kind != lgFlatThread || flat[3].depth != 3 {
		t.Fatalf("expanded agent flat = %+v", flat)
	}
}

// Herdr sidebar 2-level helpers: match Herdr panes + sub-agent tabs + Alma
// members into Legion agent groups, coalesce Alma-commanded Herdr members,
// and separate multi-level non-Legion Herdr chains (c → w → h).
func TestLegionNestHerdrHelpers(t *testing.T) {
	a := New()
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{
		"herdr:p_cmd": {
			Ref:      "herdr:p_cmd",
			Title:    "Herdr Commander",
			Children: []string{"herdr:p_b1", "herdr:p_b2", "alma:v1"},
			ChildItems: []api.LeadSummaryChild{
				{Ref: "herdr:p_b1", N: 1, Agent: "claude", Kind: "herdr", Title: "Bolt: round 1", State: "done"},
				{Ref: "herdr:p_b2", N: 2, Agent: "claude", Kind: "herdr", Title: "Bolt: round 2", State: "working"},
				{Ref: "alma:v1", N: 3, Agent: "alma", Kind: "alma", Title: "Vex: review", State: "done"},
			},
		},
		"alma:cmd2": {
			Ref:      "alma:cmd2",
			Title:    "Alma Commander",
			Children: []string{"herdr:p_sco"},
			ChildItems: []api.LeadSummaryChild{
				{Ref: "herdr:p_sco", N: 1, Agent: "codex", Kind: "herdr", Title: "Cleo: scout", State: "done"},
			},
		},
	}
	h.legionOps = map[string]api.LegionOp{
		"herdr:p_cmd": {
			ID: "op_h", Lead: "herdr:p_cmd", State: "active",
			Members: []api.LegionMember{
				{Callsign: "bolt", Role: "eng", Agent: "claude", Ref: "herdr:p_b2"},
				{Callsign: "vex", Role: "rev", Agent: "alma", Ref: "alma:v1"},
			},
		},
		"alma:cmd2": {
			ID: "op_a", Lead: "alma:cmd2", State: "active",
			Members: []api.LegionMember{
				{Callsign: "cleo", Role: "sco", Agent: "codex", Ref: "herdr:p_sco"},
			},
		},
	}
	h.allVer++

	tree := a.lgNestTreeFor("herdr:p_cmd", nil)
	if tree == nil || len(tree.Agents) != 2 {
		t.Fatalf("tree = %+v", tree)
	}
	b1 := herdr.Conversation{Tab: herdr.Tab{ID: "t_b1"}, Pane: herdr.Pane{ID: "p_b1", TabID: "t_b1", Agent: "claude", AgentStatus: herdr.StatusDone}, Title: "Bolt: round 1", Under: "t_cmd"}
	b1Sub := herdr.Conversation{Tab: herdr.Tab{ID: "t_b1_sub"}, Pane: herdr.Pane{ID: "p_b1_sub", TabID: "t_b1_sub", Agent: "claude", AgentStatus: herdr.StatusDone}, Title: "subagent helper", Under: "t_b1"}
	b2 := herdr.Conversation{Tab: herdr.Tab{ID: "t_b2"}, Pane: herdr.Pane{ID: "p_b2", TabID: "t_b2", Agent: "claude", AgentStatus: herdr.StatusWorking}, Title: "Bolt: round 2", Under: "t_cmd"}
	groups := a.hdsMatchLegionKids(tree, []herdr.Conversation{b1, b1Sub, b2}, herdr.LocalHostID, "")
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	// Bolt owns b1, its subagent b1Sub, AND b2 (3 panes total).
	if groups[0].Agent.Callsign != "bolt" || len(groups[0].Panes) != 3 || groups[0].Status != herdr.StatusWorking {
		t.Fatalf("bolt group = %+v", groups[0])
	}
	// Vex owns 1 Alma session.
	if groups[1].Agent.Callsign != "vex" || len(groups[1].Almas) != 1 || groups[1].Almas[0].ThreadID != "v1" {
		t.Fatalf("vex group = %+v", groups[1])
	}

	// Alma-commanded Herdr member ownership.
	snap := herdr.Snapshot{Panes: []herdr.Pane{{ID: "p_sco", TabID: "t_sco"}}}
	owners := a.hdsAlmaLegionOwners(snap, herdr.LocalHostID)
	if owners["t_sco"] == nil || owners["t_sco"].LeadRef != "alma:cmd2" {
		t.Fatalf("alma owners = %+v", owners)
	}

	// Non-Legion multi-level Herdr unit: c → w → h preserves depth 2.
	u := hdsUnit{
		Lead: hdsConv("c", herdr.StatusIdle),
		Kids: []herdr.Conversation{
			hdsWorker("w", "c", herdr.StatusIdle),
			hdsWorker("h", "w", herdr.StatusIdle),
		},
	}
	topKids, subs := hdsUnitDirectTree(u)
	if len(topKids) != 1 || topKids[0].RowID() != "w" || len(subs["w"]) != 1 || subs["w"][0].RowID() != "h" {
		t.Fatalf("direct tree = top:%+v subs:%+v", topKids, subs)
	}
}
