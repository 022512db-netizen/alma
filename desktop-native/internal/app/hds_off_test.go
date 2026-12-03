package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Use Herdr off leaves two tabs, Alma and Remote Desktop: the thumb moves
// between those two (Discord: OverStep).
func TestHdsThumbSpanTwoTabs(t *testing.T) {
	rects := [hdsSides]ui.Rect{{X: 0, W: 50}, {X: 52, W: 70}}
	if x, w := hdsThumbSpan(&rects, 2, 0); x != 0 || w != 50 {
		t.Errorf("at 0: %v %v", x, w)
	}
	if x, w := hdsThumbSpan(&rects, 2, 1); x != 52 || w != 70 {
		t.Errorf("at 1: %v %v", x, w)
	}
	if x, w := hdsThumbSpan(&rects, 2, 0.5); x != 26 || w != 60 {
		t.Errorf("at .5: %v %v", x, w)
	}
	three := [hdsSides]ui.Rect{{X: 0, W: 50}, {X: 52, W: 50}, {X: 104, W: 60}}
	if x, w := hdsThumbSpan(&three, 3, 2); x != 104 || w != 60 {
		t.Errorf("three at 2: %v %v", x, w)
	}
}

func TestHdsHerdrOnSetting(t *testing.T) {
	a := &App{}
	if !a.hdsHerdrOn() {
		t.Error("no settings: off")
	}
	a.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	if a.hdsHerdrOn() {
		t.Error("herdrEnabled false: on")
	}
	a.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": true}}
	if !a.hdsHerdrOn() {
		t.Error("herdrEnabled true: off")
	}
}

// Use Herdr off keeps Boards: its page is one of Alma's side, Alma's
// sidebar beside it, and is not bounced back to Alma the moment it opens
// as the herdr pages are (Discord: tovelo).
func TestHdsOffKeepsBoards(t *testing.T) {
	a := New()
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	a.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	shortcuts := func() {
		tt := ui.NewTester(func(c *ui.Context) { a.hdsShortcuts(c) }, 200, 100)
		tt.Frame()
	}
	a.navigate(bdRoute)
	shortcuts()
	if a.cvRoute() != bdRoute {
		t.Fatalf("Boards bounced to %q with Herdr off", a.cvRoute())
	}
	if a.hdsOn() {
		t.Error("Boards with Herdr off shows the herdr side")
	}
	a.navigate("/agents")
	shortcuts()
	if a.cvRoute() == "/agents" {
		t.Error("the herdr page stayed with Herdr off")
	}
	a.settingsTree = map[string]any{}
	a.navigate(bdRoute)
	if !a.hdsOn() {
		t.Error("Boards with Herdr on is not beside the herdr sidebar")
	}
}
