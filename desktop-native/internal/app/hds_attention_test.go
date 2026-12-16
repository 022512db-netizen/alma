package app

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdsConv(tab string, st herdr.AgentStatus) herdr.Conversation {
	return herdr.Conversation{Tab: herdr.Tab{ID: tab}, Pane: herdr.Pane{Agent: "claude", AgentStatus: st}}
}

func hdsIDs(cs []herdr.Conversation) string {
	s := ""
	for _, c := range cs {
		s += c.Tab.ID + " "
	}
	return s
}

func TestHdsSections(t *testing.T) {
	a := &App{}
	blocked := hdsConv("b", herdr.StatusBlocked)
	working := hdsConv("w", herdr.StatusWorking)
	idle := hdsConv("i", herdr.StatusIdle)
	shell := herdr.Conversation{Tab: herdr.Tab{ID: "sh"}, Pane: herdr.Pane{AgentStatus: herdr.StatusWorking}} // no agent
	shown := []herdr.Conversation{blocked, working, idle, shell}

	wk, st := a.hdsSections(shown, []herdr.Conversation{blocked}, "")
	if hdsIDs(wk) != "w " || hdsIDs(st) != "i sh " {
		t.Fatalf("working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}

	// Opened while working, it stays in Working once done...
	a.hdsSections(shown, []herdr.Conversation{blocked}, "w")
	done := hdsConv("w", herdr.StatusDone)
	shown2 := []herdr.Conversation{blocked, done, idle}
	wk, st = a.hdsSections(shown2, []herdr.Conversation{blocked}, "w")
	if hdsIDs(wk) != "w " || hdsIDs(st) != "i " {
		t.Fatalf("pinned: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}
	// ...and settles once another is opened.
	wk, st = a.hdsSections(shown2, []herdr.Conversation{blocked}, "i")
	if len(wk) != 0 || hdsIDs(st) != "w i " {
		t.Fatalf("unpinned: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}

	// Opened while settled, starting work promotes it into Working immediately
	// without needing to switch away first, and it stays pinned there when done.
	wk, st = a.hdsSections([]herdr.Conversation{hdsConv("i", herdr.StatusWorking)}, nil, "i")
	if hdsIDs(wk) != "i " || len(st) != 0 {
		t.Fatalf("promoted to working: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}
	wk, st = a.hdsSections([]herdr.Conversation{hdsConv("i", herdr.StatusDone)}, nil, "i")
	if hdsIDs(wk) != "i " || len(st) != 0 {
		t.Fatalf("stays pinned after promotion: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}

	// An open conversation that asks for input becomes a card; answered
	// and back at work, it lands in Working and stays there.
	wk, _ = a.hdsSections([]herdr.Conversation{blocked}, []herdr.Conversation{blocked}, "b")
	if len(wk) != 0 {
		t.Fatalf("a card is also a row: %q", hdsIDs(wk))
	}
	a.hdsSections([]herdr.Conversation{hdsConv("b", herdr.StatusWorking)}, nil, "b")
	wk, st = a.hdsSections([]herdr.Conversation{hdsConv("b", herdr.StatusIdle)}, nil, "b")
	if hdsIDs(wk) != "b " || len(st) != 0 {
		t.Fatalf("after the card: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}
}

func TestHdsSplitPinned(t *testing.T) {
	rows := []herdr.Conversation{hdsConv("a", herdr.StatusIdle), hdsConv("b", herdr.StatusBlocked), hdsConv("c", herdr.StatusWorking)}
	pinned, rest := hdsSplitPinned([]string{"c", "gone", "a"}, rows)
	if hdsIDs(pinned) != "c a " || hdsIDs(rest) != "b " {
		t.Fatalf("pinned %q rest %q", hdsIDs(pinned), hdsIDs(rest))
	}
	if hdsIDs(hdsWithout(rows, pinned)) != "b " {
		t.Fatalf("without %q", hdsIDs(hdsWithout(rows, pinned)))
	}
}

// A finished agent's dot is news: once read here it goes, though herdr still
// says done (it clears that only when the pane is looked at in herdr).
func TestHdsRowStatusReadDone(t *testing.T) {
	done := hdsConv("d", herdr.StatusDone)
	if got := hdsRowStatus(done); got != "" {
		t.Fatalf("read done row shows %q", got)
	}
	done.Unread = true
	if got := hdsRowStatus(done); got != herdr.StatusDone {
		t.Fatalf("unread done row shows %q", got)
	}
	for _, st := range []herdr.AgentStatus{herdr.StatusBlocked, herdr.StatusWorking} {
		if got := hdsRowStatus(hdsConv("x", st)); got != st {
			t.Fatalf("%s row shows %q", st, got)
		}
	}
	shell := herdr.Conversation{Pane: herdr.Pane{AgentStatus: herdr.StatusDone}, Unread: true} // no agent
	if got := hdsRowStatus(shell); got != "" {
		t.Fatalf("shell row shows %q", got)
	}
}

// A finished run, read or not, is not Needs you: scheduled checks finishing
// every few minutes buried Working there. It stays in Settled with its dot.
func TestHdsUrgentOnlyBlocked(t *testing.T) {
	a := &App{}
	blocked := hdsConv("b", herdr.StatusBlocked)
	done := hdsConv("d", herdr.StatusDone)
	done.Unread = true
	working := hdsConv("w", herdr.StatusWorking)
	shown := []herdr.Conversation{done, blocked, working}
	urgent := hdsUrgent(shown)
	if len(urgent) != 1 || urgent[0].Tab.ID != "b" {
		t.Fatalf("urgent %v", urgent)
	}
	wk, st := a.hdsSections(shown, urgent, "")
	if len(wk) != 1 || wk[0].Tab.ID != "w" || len(st) != 1 || st[0].Tab.ID != "d" {
		t.Fatalf("working %v settled %v", wk, st)
	}
	if hdsRowStatus(st[0]) != herdr.StatusDone {
		t.Fatal("the unread finished row lost its dot")
	}
}

// A tab's second agent is its lead's child: pinning the tab takes both, and
// it goes where its lead goes, under it (Discord: hanslin1666; X:
// Miaouqb5l saw it beside its lead as well).
func TestHdsSecondAgentInTab(t *testing.T) {
	lead := hdsConv("t1", herdr.StatusWorking)
	agy := herdr.Conversation{Tab: herdr.Tab{ID: "t1"}, Key: "t1/p2", Pane: herdr.Pane{ID: "p2", Agent: "antigravity", AgentStatus: herdr.StatusIdle}}
	other := hdsConv("t2", herdr.StatusIdle)
	rows := []herdr.Conversation{lead, agy, other}
	pinned, rest := hdsSplitPinned([]string{"t1"}, rows)
	if len(pinned) != 2 || pinned[1].RowID() != "t1/p2" || len(rest) != 1 {
		t.Fatalf("pinned %+v rest %+v", pinned, rest)
	}
	if got := hdsWithout(rows, []herdr.Conversation{agy}); len(got) != 2 || got[0].RowID() != "t1" {
		t.Fatalf("without the second agent %+v", got)
	}
	a := &App{}
	wk, st := a.hdsSections(rows, nil, "")
	if hdsRowIDs(wk) != "t1 t1/p2" || hdsRowIDs(st) != "t2" {
		t.Fatalf("working %q settled %q", hdsRowIDs(wk), hdsRowIDs(st))
	}
	if u := hdsUrgent([]herdr.Conversation{lead, {Tab: herdr.Tab{ID: "t1"}, Key: "t1/p2", Pane: herdr.Pane{Agent: "antigravity", AgentStatus: herdr.StatusBlocked}}}); len(u) != 1 || u[0].RowID() != "t1/p2" {
		t.Fatalf("urgent %+v", u)
	}
}

func hdsRowIDs(cs []herdr.Conversation) string {
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.RowID())
	}
	return strings.Join(ids, " ")
}

func hdsUnitIDs(us []hdsUnit) string {
	var out []string
	for _, u := range us {
		s := u.Lead.RowID()
		if len(u.Kids) > 0 {
			s += "[" + hdsRowIDs(u.Kids) + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func hdsKid(tab, pane string, st herdr.AgentStatus, at int64) herdr.Conversation {
	return herdr.Conversation{Tab: herdr.Tab{ID: tab}, Key: tab + "/" + pane, Time: at, Pane: herdr.Pane{ID: pane, Agent: "claude", AgentStatus: st}}
}

// A main chat with three sub-agents is one row with three under it, in
// both layouts: never a sub-agent beside its main chat (X: Miaouqb5l).
func TestHdsUnitsNestUnderLead(t *testing.T) {
	lead := hdsConv("t1", herdr.StatusIdle)
	rows := []herdr.Conversation{
		hdsKid("t1", "a", herdr.StatusIdle, 0), // before its lead: still under it
		lead,
		hdsConv("t2", herdr.StatusIdle),
		hdsKid("t1", "b", herdr.StatusIdle, 0),
		hdsKid("t1", "c", herdr.StatusIdle, 0),
		hdsKid("t3", "x", herdr.StatusIdle, 0), // its lead filtered out: a row of its own
	}
	if got := hdsUnitIDs(hdsUnits(rows)); got != "t1[t1/a t1/b t1/c] t2 t3/x" {
		t.Fatalf("units %q", got)
	}
}

// A unit sections by its most urgent agent: one sub-agent working puts the
// whole tab in Working, one asking puts it in Needs you and out of both.
func TestHdsSectionsByUnit(t *testing.T) {
	a := &App{}
	rows := []herdr.Conversation{
		hdsConv("t1", herdr.StatusIdle), hdsKid("t1", "a", herdr.StatusWorking, 0), hdsKid("t1", "b", herdr.StatusIdle, 0),
		hdsConv("t2", herdr.StatusIdle), hdsKid("t2", "a", herdr.StatusBlocked, 0),
		hdsConv("t3", herdr.StatusIdle),
	}
	urgent := hdsUrgent(rows)
	if hdsRowIDs(urgent) != "t2/a" {
		t.Fatalf("urgent %q", hdsRowIDs(urgent))
	}
	if got := hdsRowIDs(hdsTabsOf(rows, urgent)); got != "t2 t2/a" {
		t.Fatalf("needs you %q", got)
	}
	wk, st := a.hdsSections(rows, urgent, "")
	if hdsRowIDs(wk) != "t1 t1/a t1/b" || hdsRowIDs(st) != "t3" {
		t.Fatalf("working %q settled %q", hdsRowIDs(wk), hdsRowIDs(st))
	}
	// The open sub-agent's unit stays where it was opened.
	a.hdsSections(rows, urgent, "t1/b")
	rows[1].Pane.AgentStatus = herdr.StatusIdle
	if wk, _ = a.hdsSections(rows, urgent, "t1/b"); hdsRowIDs(wk) != "t1 t1/a t1/b" {
		t.Fatalf("open unit moved: working %q", hdsRowIDs(wk))
	}
}

// Settled by time: a unit is dated by its newest agent and its sub-agents
// stay under it, whatever their own times.
func TestHdsByTimeKeepsUnits(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	old := hdsConv("t1", herdr.StatusIdle)
	old.Time = ms(72 * time.Hour)
	mid := hdsConv("t2", herdr.StatusIdle)
	mid.Time = ms(2 * time.Hour)
	got := hdsByTime([]herdr.Conversation{old, hdsKid("t1", "a", herdr.StatusIdle, ms(time.Hour)), hdsKid("t1", "b", herdr.StatusIdle, ms(100*time.Hour)), mid}, now)
	if s := hdsRowIDs(got[hdsTToday]); s != "t1 t1/a t1/b t2" {
		t.Fatalf("today %q", s)
	}
	for sec := hdsTYesterday; sec < hdsTCount; sec++ {
		if len(got[sec]) != 0 {
			t.Fatalf("section %d %q", sec, hdsRowIDs(got[sec]))
		}
	}
}

// hdsWorker is a swarm worker's tab, listed Under its coordinator's.
func hdsWorker(tab, under string, st herdr.AgentStatus) herdr.Conversation {
	cv := hdsConv(tab, st)
	cv.Under = under
	return cv
}

// A swarm's workers are their own tabs: listed once, under their
// coordinator's row, in every list; on their own only when it is not there
// (X: Miaouqb5l).
func TestHdsSwarmWorkersUnderCoordinator(t *testing.T) {
	rows := []herdr.Conversation{
		hdsWorker("w1", "c", herdr.StatusIdle), // before its coordinator: still under it
		hdsConv("c", herdr.StatusIdle),
		hdsConv("x", herdr.StatusIdle),
		hdsWorker("w2", "c", herdr.StatusIdle),
		hdsKid("w2", "p", herdr.StatusIdle, 0), // a worker's own further agent
		hdsWorker("w3", "c", herdr.StatusIdle),
		hdsWorker("o1", "gone", herdr.StatusIdle), // its coordinator not listed
	}
	if got := hdsUnitIDs(hdsUnits(rows)); got != "c[w1 w2 w2/p w3] x o1" {
		t.Fatalf("units %q", got)
	}
	// A worker of a worker goes up to the top coordinator.
	chain := []herdr.Conversation{hdsConv("c", herdr.StatusIdle), hdsWorker("w", "c", herdr.StatusIdle), hdsWorker("h", "w", herdr.StatusIdle)}
	if got := hdsUnitIDs(hdsUnits(chain)); got != "c[w h]" {
		t.Fatalf("chain %q", got)
	}

	// A worker asking takes its coordinator into Needs you, with the rest.
	a := &App{}
	rows[5].Pane.AgentStatus = herdr.StatusBlocked
	urgent := hdsUrgent(rows)
	if got := hdsRowIDs(hdsTabsOf(rows, urgent)); got != "w1 c w2 w2/p w3" {
		t.Fatalf("needs you %q", got)
	}
	wk, st := a.hdsSections(rows, urgent, "")
	if hdsRowIDs(wk) != "" || hdsRowIDs(st) != "x o1" {
		t.Fatalf("working %q settled %q", hdsRowIDs(wk), hdsRowIDs(st))
	}
	// One working puts the coordinator in Working.
	rows[5].Pane.AgentStatus = herdr.StatusWorking
	wk, st = a.hdsSections(rows, nil, "")
	if got := hdsUnitIDs(hdsUnits(wk)); got != "c[w1 w2 w2/p w3]" || hdsRowIDs(st) != "x o1" {
		t.Fatalf("working %q settled %q", got, hdsRowIDs(st))
	}

	// Pinning the coordinator takes its workers along.
	pinned, rest := hdsSplitPinned([]string{"c"}, rows)
	if hdsUnitIDs(hdsUnits(pinned)) != "c[w1 w2 w2/p w3]" || hdsRowIDs(rest) != "x o1" {
		t.Fatalf("pinned %q rest %q", hdsUnitIDs(hdsUnits(pinned)), hdsRowIDs(rest))
	}

	// A search that finds a worker shows it under its coordinator.
	found := hdsWithLeads(rows, []herdr.Conversation{rows[3], rows[2]})
	if got := hdsUnitIDs(hdsUnits(found)); got != "c[w2] x" {
		t.Fatalf("found %q", got)
	}
}

// Who works for whom, from GET /api/herdr/swarms and the snapshot: a
// worker's tab maps to its coordinator's; a member in the coordinator's
// own tab, or one gone, maps to nothing.
func TestHdsSwarmUnder(t *testing.T) {
	teams := hdsParseSwarms(map[string]any{"swarms": []any{
		map[string]any{"coordinatorPane": "p1", "panes": []any{"p1", "p2", "p3", "p4", "gone"}},
		map[string]any{"coordinatorPane": "gone", "panes": []any{"p5"}},
		map[string]any{"panes": []any{"p6"}},
	}})
	if len(teams) != 2 || teams[0].Lead != "p1" || strings.Join(teams[0].Panes, ",") != "p2,p3,p4,gone" {
		t.Fatalf("teams %+v", teams)
	}
	snap := herdr.Snapshot{Panes: []herdr.Pane{
		{ID: "p1", TabID: "c"}, {ID: "p2", TabID: "w1"}, {ID: "p3", TabID: "w2"}, {ID: "p4", TabID: "c"}, {ID: "p5", TabID: "w5"},
	}}
	under := hdsSwarmUnder(snap, teams)
	if len(under) != 2 || under["w1"] != "c" || under["w2"] != "c" {
		t.Fatalf("under %v", under)
	}
}

// A lead's herdr members on the same computer sit under it: a legion
// commander's members are not rows of their own (Discord: 毛丁). Alma
// threads and another computer's panes are left out.
func TestHdsLeadTeams(t *testing.T) {
	all := map[string]api.LeadSummary{
		"herdr:p1":     {Ref: "herdr:p1", Children: []string{"herdr:p2", "alma:T9", "herdr:m2/p3", "herdr:p1"}},
		"alma:T1":      {Ref: "alma:T1", Children: []string{"herdr:p4"}},
		"herdr:m2/p5":  {Ref: "herdr:m2/p5", Children: []string{"herdr:m2/p6", "herdr:p7"}},
		"herdr:lonely": {Ref: "herdr:lonely"},
	}
	local := hdsLeadTeams(all, herdr.LocalHostID)
	if len(local) != 1 || local[0].Lead != "p1" || strings.Join(local[0].Panes, ",") != "p2" {
		t.Fatalf("local %+v", local)
	}
	remote := hdsLeadTeams(all, "m2")
	if len(remote) != 1 || remote[0].Lead != "p5" || strings.Join(remote[0].Panes, ",") != "p6" {
		t.Fatalf("remote %+v", remote)
	}
	snap := herdr.Snapshot{Panes: []herdr.Pane{{ID: "p1", TabID: "c"}, {ID: "p2", TabID: "w"}}}
	if under := hdsSwarmUnder(snap, local); len(under) != 1 || under["w"] != "c" {
		t.Fatalf("under %v", under)
	}
}

// X: @Orz_C — 1 main agent + 4 child agents (2 same-tab helpers + 2 separate-tab
// children) must all nest into one tree under main, PrimaryPane must keep main
// as the lead even when ordered after children or briefly lacking Agent, and
// pinning a child tab must not rip it out of its parent's tree.
func TestHdsParentUnderFiveAgentTree(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w1", Label: "proj"}, {ID: "w2", Label: "other"}},
		Tabs: []herdr.Tab{
			{ID: "t-c3", WorkspaceID: "w1"},
			{ID: "t-c4", WorkspaceID: "w2"},
			{ID: "t-main", WorkspaceID: "w1"},
		},
		Panes: []herdr.Pane{
			// Child c1 appears BEFORE main in the same tab!
			{ID: "p-c1", TabID: "t-main", WorkspaceID: "w1", Agent: "omp", AgentStatus: herdr.StatusWorking, Parent: "p-main"},
			{ID: "p-main", TabID: "t-main", WorkspaceID: "w1", Agent: "omp", AgentStatus: herdr.StatusIdle},
			{ID: "p-c2", TabID: "t-main", WorkspaceID: "w1", Agent: "omp", AgentStatus: herdr.StatusDone, Parent: "p-main"},
			{ID: "p-c3", TabID: "t-c3", WorkspaceID: "w1", Agent: "omp", AgentStatus: herdr.StatusWorking, Parent: "p-main"},
			{ID: "p-c4", TabID: "t-c4", WorkspaceID: "w2", Agent: "omp", AgentStatus: herdr.StatusDone, Parent: "p-main"},
		},
	}
	if lead := herdr.PrimaryPane(snap, snap.Tabs[2]); lead == nil || lead.ID != "p-main" {
		t.Fatalf("PrimaryPane = %+v, want p-main", lead)
	}
	// Even if main temporarily has empty Agent while restarting, it remains lead over its children.
	restarting := snap
	restarting.Panes = append([]herdr.Pane(nil), snap.Panes...)
	restarting.Panes[1].Agent = ""
	if lead := herdr.PrimaryPane(restarting, snap.Tabs[2]); lead == nil || lead.ID != "p-main" {
		t.Fatalf("PrimaryPane while restarting = %+v, want p-main", lead)
	}

	under := hdsParentUnder(snap)
	if len(under) != 2 || under["t-c3"] != "t-main" || under["t-c4"] != "t-main" {
		t.Fatalf("hdsParentUnder = %v", under)
	}
	rows := herdr.Conversations(snap, nil, "")
	for i := range rows {
		rows[i].Under = under[rows[i].Tab.ID]
	}
	units := hdsUnits(rows)
	if got := hdsUnitIDs(units); got != "t-main[t-c3 t-main/p-c1 t-main/p-c2 t-c4]" {
		t.Fatalf("5-agent tree split: got %q", got)
	}

	// Pinning a child tab alone must NOT tear it out of its parent's tree.
	pinned, rest := hdsSplitPinned([]string{"t-c3"}, rows)
	if len(pinned) != 0 || hdsUnitIDs(hdsUnits(rest)) != "t-main[t-c3 t-main/p-c1 t-main/p-c2 t-c4]" {
		t.Fatalf("pinning child tore tree: pinned=%d rest=%q", len(pinned), hdsUnitIDs(hdsUnits(rest)))
	}
	// Pinning main takes all 4 children along.
	pinned, rest = hdsSplitPinned([]string{"t-main"}, rows)
	if len(rest) != 0 || hdsUnitIDs(hdsUnits(pinned)) != "t-main[t-c3 t-main/p-c1 t-main/p-c2 t-c4]" {
		t.Fatalf("pinning main lost children: pinned=%q rest=%d", hdsUnitIDs(hdsUnits(pinned)), len(rest))
	}
}
