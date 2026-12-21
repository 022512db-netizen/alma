package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// This computer set to Alma only, the window on another computer that
// uses both: the sidebar's tabs follow that computer's own Use, not this
// one's (Discord: -。-). Back on this computer, they follow this one's.
func TestHdsShownUseFollowsShownComputer(t *testing.T) {
	r := &App{}
	r.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	k := &App{}
	k.rc.parent = r
	r.rc.kids = map[string]*App{"mac2": k}

	if alma, herdrOn := r.hdsShownUse(); !alma || herdrOn {
		t.Fatalf("this computer, Alma only: %v %v", alma, herdrOn)
	}
	r.rc.sel = "mac2"
	if alma, herdrOn := r.hdsShownUse(); !alma || herdrOn {
		t.Errorf("other computer's Use not read yet: this one's expected, got %v %v", alma, herdrOn)
	}
	use := hdsUseOf(nil, nil)
	k.rc.hostUse = &use
	if alma, herdrOn := r.hdsShownUse(); !alma || !herdrOn {
		t.Errorf("other computer uses both: %v %v", alma, herdrOn)
	}
	if alma, herdrOn := k.hdsShownUse(); !alma || !herdrOn {
		t.Errorf("asked from the remote chat: %v %v", alma, herdrOn)
	}
	if !r.hdsAlmaOn() || r.hdsHerdrOn() {
		t.Error("this computer's own Use changed")
	}
	use = hdsUseOf(false, true)
	if alma, herdrOn := r.hdsShownUse(); alma || !herdrOn {
		t.Errorf("other computer Herdr only: %v %v", alma, herdrOn)
	}
	// The two sides on different computers: this computer's.
	r.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false, "syncSidebarHost": false}}
	if alma, herdrOn := r.hdsShownUse(); !alma || herdrOn {
		t.Errorf("sides apart: this one's expected, got %v %v", alma, herdrOn)
	}
	r.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	r.rc.sel = herdr.LocalHostID
	if alma, herdrOn := r.hdsShownUse(); !alma || herdrOn {
		t.Errorf("back on this computer: %v %v", alma, herdrOn)
	}
}

func TestHdsUseOf(t *testing.T) {
	for _, c := range []struct {
		alma, herdrV any
		want         [2]bool
	}{
		{nil, nil, [2]bool{true, true}},
		{false, nil, [2]bool{false, true}},
		{nil, false, [2]bool{true, false}},
		{false, false, [2]bool{true, false}}, // never both off
		{true, true, [2]bool{true, true}},
	} {
		if got := hdsUseOf(c.alma, c.herdrV); got != c.want {
			t.Errorf("hdsUseOf(%v, %v) = %v, want %v", c.alma, c.herdrV, got, c.want)
		}
	}
}

// The toggle itself: Alma only here, the window on a computer that uses
// both, so Herdr's tab is there.
func TestHdsToggleShowsOtherComputersUse(t *testing.T) {
	hdsNoOtherComputer(t)
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a := New()
	defer a.Close()
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	a.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	k := &App{}
	k.rc.parent = a
	use := hdsUseOf(nil, nil)
	k.rc.hostUse = &use
	a.rc.kids = map[string]*App{"mac2": k}
	tt := ui.NewTester(func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Children(func() { a.hdsToggle(c, pl, 8) })
	}, 280, 60)
	for range 4 {
		tt.Frame()
	}
	if _, ok := tt.Find("Herdr"); ok {
		t.Errorf("this computer is Alma only, yet a Herdr tab; texts %v", tt.Texts())
	}
	a.rc.sel = "mac2"
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Alma", "Herdr"} {
		if _, ok := tt.Find(s); !ok {
			t.Errorf("on the other computer, no %s tab; texts %v", s, tt.Texts())
		}
	}
}
