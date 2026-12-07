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

// TestHdsRenameAuto: a named tab's rename dialog offers its automatic name
// back, which clears the label; an unnamed tab's dialog doesn't offer it.
func TestHdsRenameAuto(t *testing.T) {
	for _, named := range []bool{true, false} {
		tab := herdr.Tab{ID: "t1", WorkspaceID: "w", Number: 3}
		if named {
			tab.Label = "my name"
		}
		var sel hdsSel // no Store: the click clears the name but sends nothing
		sel.State.Snapshot = herdr.Snapshot{Tabs: []herdr.Tab{tab}, Panes: []herdr.Pane{{ID: "p1", WorkspaceID: "w", TabID: "t1", Agent: "claude"}}}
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
		if dir := os.Getenv("HDS_SHOTS"); dir != "" && named {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(dir+"/rename-auto.png", buf.Bytes(), 0o644)
		}
		err := tt.Click("Name automatically")
		if !named {
			if err == nil {
				t.Error("an unnamed tab offered its automatic name")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.hds.renameText != "" {
			t.Errorf("name %q", a.hds.renameText)
		}
	}
}
