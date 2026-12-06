package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestHdsCloseDontAskAgain: the close-tab confirm's "Don't ask again" turns
// the confirm off once the tab is closed (Discord: jym); a workspace's close
// has no such box. Shots go to $HDS_SHOTS.
func TestHdsCloseDontAskAgain(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if !hdsCloseConfirmOn() {
		t.Fatal("closing a tab asks first by default")
	}
	tab := herdr.Tab{ID: "t1", WorkspaceID: "w", Number: 1, Label: "Tab 1"}
	var sel hdsSel // no Store: Close sends nothing
	p := theme.Light()
	run := func(pd hdsPending, shot string) (*App, *ui.Tester) {
		a := &App{ctx: context.Background()}
		a.hdsAsk(&pd)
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
			_ = os.WriteFile(dir+"/"+shot+".png", buf.Bytes(), 0o644)
		}
		return a, tt
	}

	if _, tt := run(hdsPending{kind: "closeWorkspace", ws: herdr.Workspace{Label: "alma"}}, "close-ws"); tt.Click("Don't ask again") == nil {
		t.Fatal("closing a workspace offers Don't ask again")
	}

	// Ticked, then cancelled: still asks.
	a, tt := run(hdsPending{kind: "closeTab", tab: tab}, "close-tab")
	if err := tt.Click("Don't ask again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.hds.closeSkip {
		t.Fatal("the box did not tick")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hdsCloseConfirmOn() {
		t.Fatal("Cancel turned the confirm off")
	}

	// Ticked, then Close tab: off.
	a, tt = run(hdsPending{kind: "closeTab", tab: tab}, "close-tab-2")
	if a.hds.closeSkip {
		t.Fatal("the box stayed ticked from the last time")
	}
	if err := tt.Click("Don't ask again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if hdsCloseConfirmOn() {
		t.Fatal("Don't ask again did not stick")
	}
	if a.hds.pending != nil {
		t.Fatal("the dialog stayed open")
	}
}
