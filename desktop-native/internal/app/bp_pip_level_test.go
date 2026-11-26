package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The browser PiP stays with the main window unless the user keeps it
// above other apps (Discord: nb5p: it floated over every app with Alma in
// the background).
func TestBpPipPlacement(t *testing.T) {
	main := &mygo.Window{}
	if got := bpPipPlacementFor(main, false); got.parent != main || got.onTop || got.allSpaces {
		t.Fatalf("default placement %+v: want the main window's child, not on top", got)
	}
	if got := bpPipPlacementFor(main, true); got.parent != nil || !got.onTop || !got.allSpaces {
		t.Fatalf("above-apps placement %+v: want a free always-on-top panel on every Space", got)
	}
}

func TestBpPipSettings(t *testing.T) {
	a := &App{}
	if a.bpPipAboveApps() || !a.bpPipAutoShow() {
		t.Fatalf("defaults: aboveApps %v autoShow %v, want false true", a.bpPipAboveApps(), a.bpPipAutoShow())
	}
	old := map[string]any{"chat": map[string]any{"defaultModel": "p:m"}}
	a.settingsTree = old
	a.bpPipSetChat("browserPipAboveApps", true)
	a.bpPipSetChat("browserAutoPip", false)
	if !a.bpPipAboveApps() || a.bpPipAutoShow() {
		t.Fatalf("after set: aboveApps %v autoShow %v", a.bpPipAboveApps(), a.bpPipAutoShow())
	}
	if a.settingAt("chat.defaultModel") != "p:m" {
		t.Fatalf("other chat settings lost: %v", a.settingsTree)
	}
	// A new tree, so an open Settings window takes it up (settings.go begin).
	if chat := old["chat"].(map[string]any); len(chat) != 1 {
		t.Fatalf("the previous tree was written in place: %v", chat)
	}
	b := &App{}
	b.bpPipSetChat("browserPipAboveApps", true) // no tree yet
	if !b.bpPipAboveApps() {
		t.Fatal("set on an empty tree did not take")
	}
}

// The panel's context menu shows both settings checked as they stand, and
// turning the automatic show off closes the panel.
func TestBpPipMenu(t *testing.T) {
	pe, pl := ui.EditMenu, ui.LinkMenu
	t.Cleanup(func() { ui.EditMenu, ui.LinkMenu = pe, pl })
	menusContextMenu()

	a := &App{}
	defer bpPipForget(a)
	ps := &a.bpS().pip
	ps.items = []bpPipItem{{id: "browser:x", kind: "browser", label: "Browser"}}
	ps.active = "browser:x"
	pt := ui.NewTester(a.bpPipView, bpPipW, bpPipH)
	pt.Frame()
	pt.RightClickAt(bpPipW/2, bpPipH/2)
	want := []string{"Show automatically", "Keep above other apps"}
	if got := pt.Menu(); !slices.Equal(got, want) {
		t.Fatalf("menu %q, want %q", got, want)
	}
	if err := pt.ChooseMenuItem("Show automatically"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if a.bpPipAutoShow() {
		t.Fatal("Show automatically did not turn chat.browserAutoPip off")
	}
	if len(ps.items) != 0 {
		t.Fatalf("the panel stayed open: %d items", len(ps.items))
	}
	// Choosing it again turns it back on.
	pt.RightClickAt(bpPipW/2, bpPipH/2)
	if err := pt.ChooseMenuItem("Show automatically"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !a.bpPipAutoShow() {
		t.Fatal("Show automatically did not turn chat.browserAutoPip back on")
	}
	// Keep above other apps flips its setting (no window here to make again).
	pt.RightClickAt(bpPipW/2, bpPipH/2)
	if err := pt.ChooseMenuItem("Keep above other apps"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !a.bpPipAboveApps() {
		t.Fatal("Keep above other apps did not turn chat.browserPipAboveApps on")
	}
}

// A placement changed in Settings reaches only an open panel made with the
// other one; nothing happens without a panel.
func TestBpPipLevelFrameNoWindow(t *testing.T) {
	a := &App{}
	defer bpPipForget(a)
	a.settingsTree = map[string]any{"chat": map[string]any{"browserPipAboveApps": true}}
	a.bpPipLevelFrame()
	if ps := &a.bpS().pip; ps.win != nil || ps.opening {
		t.Fatalf("a placement change opened a panel: %+v", ps)
	}
}

func bpPipForget(a *App) {
	bpStatesMu.Lock()
	delete(bpStates, a)
	bpStatesMu.Unlock()
}
