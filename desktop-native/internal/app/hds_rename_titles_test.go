package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestHdsRenameSessionTitles: the rename-tab dialog lists the tab's session
// titles, and clicking one takes it as the name. Shots go to $HDS_SHOTS.
func TestHdsRenameSessionTitles(t *testing.T) {
	tab := herdr.Tab{ID: "t1", WorkspaceID: "w", Number: 96, Label: "96"}
	var sel hdsSel // no Store: the click fills the name but sends nothing
	sel.State.Snapshot = herdr.Snapshot{Tabs: []herdr.Tab{tab}, Panes: []herdr.Pane{
		{ID: "p1", WorkspaceID: "w", TabID: "t1", Agent: "claude", Title: "✳ Rename tab offers session titles"},
		{ID: "p2", WorkspaceID: "w", TabID: "t1", Title: "zsh"},
	}}
	for _, dark := range []bool{false, true} {
		p, name := theme.Light(), "light"
		if dark {
			p, name = theme.Dark(), "dark"
		}
		a := &App{ctx: context.Background()}
		a.hdsAsk(&hdsPending{kind: "renameTab", tab: tab})
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).FillWidth().FillHeight().Background(p.Background)
			a.hdsDialogs(c, p, sel)
		}, 640, 420)
		for i := 0; i < 30; i++ {
			tt.Frame()
			tt.Advance(16 * time.Millisecond) // the dialog fades in
		}
		if dir := os.Getenv("HDS_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(dir+"/rename-"+name+".png", buf.Bytes(), 0o644)
		}
		if err := tt.Click("Rename tab offers session titles"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.hds.renameText != "Rename tab offers session titles" {
			t.Errorf("name %q", a.hds.renameText)
		}
	}
}

// TestHdsRenameTurnTitleSuggestion: a pi tab whose terminal title only names
// the agent ("π - alma") still offers its latest turn's title under the name
// field, and clicking it takes it as the name.
func TestHdsRenameTurnTitleSuggestion(t *testing.T) {
	tab := herdr.Tab{ID: "t1", WorkspaceID: "w", Number: 159}
	var sel hdsSel
	sel.State.Snapshot = herdr.Snapshot{Tabs: []herdr.Tab{tab}, Panes: []herdr.Pane{
		{ID: "p1", WorkspaceID: "w", TabID: "t1", Agent: "pi", Title: "π - alma", TurnTitle: "恢复重命名名称建议"},
	}}
	p := theme.Light()
	a := &App{ctx: context.Background()}
	a.hdsAsk(&hdsPending{kind: "renameTab", tab: tab})
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).FillWidth().FillHeight().Background(p.Background)
		a.hdsDialogs(c, p, sel)
	}, 640, 420)
	for i := 0; i < 30; i++ {
		tt.Frame()
		tt.Advance(16 * time.Millisecond)
	}
	if dir := os.Getenv("HDS_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(dir+"/rename-pi-turn.png", buf.Bytes(), 0o644)
	}
	if err := tt.Click("恢复重命名名称建议"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hds.renameText != "恢复重命名名称建议" {
		t.Errorf("name %q", a.hds.renameText)
	}
}
