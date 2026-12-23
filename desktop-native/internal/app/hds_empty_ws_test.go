package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A workspace whose last tab was closed keeps its name in the list by
// workspace (Discord: Ian), one that only has other rows to show elsewhere
// doesn't get a bare header.
func TestHdsEmptyWorkspaceStaysListed(t *testing.T) {
	a := &App{}
	a.hds.byWorkspace = true
	p := theme.Light()
	cv := herdr.Conversation{
		Tab:   herdr.Tab{ID: "t1", WorkspaceID: "w1", Label: "Refactor billing"},
		Pane:  herdr.Pane{ID: "hc:p1", TabID: "t1", WorkspaceID: "w1", Agent: "codex", AgentStatus: herdr.StatusIdle},
		Title: "Refactor billing",
	}
	sel := hdsSel{State: herdr.State{Snapshot: herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w1", Label: "alma"}, {ID: "w2", Label: "emptied"}, {ID: "w3", Label: "elsewhere"}},
		Tabs:       []herdr.Tab{cv.Tab, {ID: "t3", WorkspaceID: "w3"}},
		Panes:      []herdr.Pane{cv.Pane, {ID: "hc:p3", TabID: "t3", WorkspaceID: "w3"}},
	}}}
	texts := func() string {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(260).Children(func() {
				a.hdsSpaces(c, p, sel, nil, []herdr.Conversation{cv}, "", true, time.Now().UnixMilli())
			})
		}, 280, 300)
		tt.Frame()
		return strings.Join(tt.Texts(), " | ")
	}
	got := texts()
	if !strings.Contains(got, "Refactor billing") || !strings.Contains(got, "emptied") || strings.Contains(got, "elsewhere") {
		t.Fatalf("list by workspace: %s", got)
	}
	a.hds.unreadOnly = true
	if got := texts(); strings.Contains(got, "emptied") {
		t.Fatalf("unread only: %s", got)
	}
	if !hdsAnyEmptySpace(sel.State.Snapshot) || hdsAnyEmptySpace(herdr.Snapshot{}) {
		t.Fatal("hdsAnyEmptySpace")
	}
}
