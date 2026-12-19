package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A split pane's header has its own Subagents entry, which opens the tab on
// that pane (Discord: tangcuyu): the top bar's toggle is the routed pane's.
func TestDockAgentsPaneEntry(t *testing.T) {
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	a := &App{
		current: "t1",
		threads: []api.Thread{{ID: "t1", Title: "Auth refactor"}, {ID: "t2", Title: "Billing fix"}},
		states: map[string]*threadState{
			"t1": {id: "t1", data: &api.ThreadWithMessages{
				Thread:   api.Thread{ID: "t1"},
				Messages: []api.Message{testSubagentMsg("m1", "c1", "Inspect OAuth", "Explore", "input-available", "")},
			}},
			"t2": {id: "t2", data: &api.ThreadWithMessages{
				Thread:   api.Thread{ID: "t2"},
				Messages: []api.Message{testSubagentMsg("m2", "c2", "Audit invoices", "general-purpose", "output-available", "ok")},
			}},
		},
	}
	a.cvs.loaded = true
	testDockAgentsCleanup(t, a)
	s := a.artSFor(false)
	s.open = true
	s.tab = artTabFiles

	// One chat, no split: the top bar's toggle is the only entry.
	a.artAgentsFrame()
	pane := ""
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { a.artAgentsPaneEntry(c, theme.Light(), pane) })
	}, 200, 40)
	pane = "t1"
	tt.Frame()
	if hasFind(tt, "Subagents") {
		t.Fatalf("an unsplit chat shows a pane entry")
	}

	a.cvs.trees = cvSplitInsert(nil, "t1", "t2", "right")
	a.artAgentsFrame()
	pane = "t2"
	tt.Frame()
	if err := tt.Click("Subagents"); err != nil {
		t.Fatalf("click the right pane's Subagents: %v", err)
	}
	if s.tab != artTabAgents {
		t.Fatalf("tab = %q, want agents", s.tab)
	}
	if id, all := a.artAgentsPick(s, a.artAgentPanes(s)); id != "t2" || all {
		t.Fatalf("picked = %q all=%v, want the right pane t2", id, all)
	}

	// A pane that started none has no entry.
	a.states["t2"].data.Messages = nil
	a.artAgentsFrame()
	tt.Frame()
	if hasFind(tt, "Subagents") {
		t.Fatalf("a pane without subagents shows an entry")
	}
}

func hasFind(tt *ui.Tester, s string) bool { _, ok := tt.Find(s); return ok }
