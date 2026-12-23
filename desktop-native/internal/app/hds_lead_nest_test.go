package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The agents an Alma chat started sit under that chat in the herdr list and
// fold with it (Discord: 毛丁); the rest of the list stays as it was.
func TestHdsAlmaLeadHoldsItsAgents(t *testing.T) {
	a := New()
	a.threads = []api.Thread{{ID: "lead", Title: "Ship the site"}, {ID: "solo", Title: "Ask once"}}
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{
		"alma:lead": {Ref: "alma:lead", Children: []string{"herdr:p1", "herdr:p2", "herdr:p3", "alma:x"}},
		"alma:solo": {Ref: "alma:solo", Children: []string{"herdr:p5"}},
	}
	h.allVer++

	var snap herdr.Snapshot
	snap.Workspaces = []herdr.Workspace{{ID: "w1", Label: "alma"}}
	var units []hdsUnit
	for i, title := range []string{"Write the copy", "Build the page", "Check the links", "My own agent", "Only one"} {
		n := string(rune('1' + i))
		cv := herdr.Conversation{
			Tab:   herdr.Tab{ID: "t" + n, WorkspaceID: "w1", Label: title},
			Pane:  herdr.Pane{ID: "p" + n, TabID: "t" + n, WorkspaceID: "w1", Agent: "claude", AgentStatus: herdr.StatusIdle},
			Title: title, Key: "t" + n, Time: time.Now().UnixMilli(),
		}
		snap.Tabs = append(snap.Tabs, cv.Tab)
		snap.Panes = append(snap.Panes, cv.Pane)
		units = append(units, hdsUnit{Lead: cv})
	}
	sel := hdsSel{Host: &herdr.Host{ID: herdr.LocalHostID}, State: herdr.State{Snapshot: snap}}

	leads := a.hdsAlmaLeads(snap, "")
	if len(leads) != 4 || leads["t1"] != leads["t3"] || leads["t1"].id != "lead" || leads["t4"] != nil {
		t.Fatalf("leads = %+v", leads)
	}
	if by := hdsLeadUnits(leads, units); len(by) != 1 || len(by["lead"]) != 3 {
		t.Fatalf("units by lead = %+v", by)
	}

	active := ""
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Padding(8).Background(p.Card).Children(func() {
			a.hdsRenderBlocks(c, p, sel, "test", units, false, active, time.Now().UnixMilli(), false, false)
		})
	}, 300, 320)
	tt.SetScale(2)
	frames := func() string {
		for range 30 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		return strings.Join(tt.Texts(), " | ")
	}
	got := frames()
	rfSave(t, tt, "herdr-lead-open")
	if strings.Count(got, "Ship the site") != 2 || /* its row and the row's label */ !strings.Contains(got, "Check the links") || strings.Contains(got, "Ask once") {
		t.Fatalf("open: %s", got)
	}
	kid, _ := tt.Find("Write the copy")
	own, _ := tt.Find("My own agent")
	if kid.X <= own.X {
		t.Fatalf("its agent starts at %v, one of the person's at %v", kid.X, own.X)
	}

	if err := tt.Click("Hide its threads"); err != nil {
		t.Fatal(err)
	}
	got = frames()
	rfSave(t, tt, "herdr-lead-folded")
	if strings.Contains(got, "Write the copy") || !strings.Contains(got, "Ship the site") || !strings.Contains(got, "My own agent") {
		t.Fatalf("folded: %s", got)
	}
	if !a.leadFolded("lead") {
		t.Fatal("the fold is not the chat's in Alma's sidebar")
	}
	active = "t2"
	if got = frames(); !strings.Contains(got, "Build the page") || strings.Contains(got, "Check the links") {
		t.Fatalf("folded with one open: %s", got)
	}

	// Folded, a chat's agents take one place of the short merged list.
	five := func(u hdsUnit) string {
		if ld := leads[u.Lead.Tab.ID]; ld != nil {
			return ld.id
		}
		return ""
	}
	if shown, more := hdsMergeShownBy(units, false, "", five); len(shown) != 5 || more != 0 {
		t.Fatalf("merged: %d shown, %d more", len(shown), more)
	}

	// A deleted chat lets its agents go; a Legion keeps its own block.
	a.goneThreads = map[string]bool{"lead": true}
	if l := a.hdsAlmaLeads(snap, ""); l["t1"] != nil || l["t5"] == nil {
		t.Fatalf("a deleted chat's agents = %+v", l)
	}
	a.goneThreads = nil
	h.legionOps = map[string]api.LegionOp{"alma:lead": {ID: "op", Lead: "alma:lead"}}
	if l := a.hdsAlmaLeads(snap, ""); l["t1"] != nil {
		t.Fatalf("a Legion's agents = %+v", l)
	}
}

// A running chat's running chats go under it in the Running part, also
// while it is the open one, and fold with it (Discord: 毛丁).
func TestSbStatusNestsLeadChildren(t *testing.T) {
	a, tt := sbStatusApp(t)
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{"alma:c4": {Ref: "alma:c4", Title: "Chat 4", Children: []string{"alma:c2", "alma:c5"}}}
	h.allVer++
	a.generating = map[string]bool{"c1": true, "c2": true, "c4": true, "c5": true}
	a.sbTouch()
	list := func() string {
		s := ""
		for _, r := range a.sbStatusRows() {
			if r.under {
				s += ">"
			}
			s += r.t.ID + " "
		}
		return s
	}
	if got := list(); got != "c1 c4 >c2 >c5 " {
		t.Fatalf("rows = %q", got)
	}
	sbStatusFrames(tt)
	rfSave(t, tt, "status-nest-open")
	lead, _ := tt.Find("Chat 4")
	kid, _ := tt.Find("Chat 5")
	if kid.X <= lead.X || kid.Y <= lead.Y {
		t.Fatalf("lead at %+v, its chat at %+v", lead, kid)
	}

	h.nest.folded = map[string]bool{"c4": true}
	if got := list(); got != "c1 c4 " {
		t.Fatalf("folded rows = %q", got)
	}
	a.sbTouch()
	sbStatusFrames(tt)
	rfSave(t, tt, "status-nest-folded")
	h.nest.folded = nil

	// Open, the lead is there for its chats and goes with them.
	a.sb.proj.statusListed = nil
	a.current = "c4"
	if got := list(); got != "c1 c4 >c2 >c5 " {
		t.Fatalf("open lead's rows = %q", got)
	}
	if a.sb.proj.statusListed["c4"] {
		t.Fatal("the open lead counts as opened from the group")
	}
	a.generating = map[string]bool{"c1": true, "c4": true}
	if got := list(); got != "c1 " {
		t.Fatalf("open lead alone = %q", got)
	}
}
