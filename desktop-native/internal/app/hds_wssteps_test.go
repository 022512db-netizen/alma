package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A dark colour scheme's accent is its green: the chosen workspace card
// (Cards and Deck) must stay a neutral step up, as in the default dark
// (Discord: nian1).
func TestHdsWsStepsStayNeutralInADarkScheme(t *testing.T) {
	def := theme.Dark()
	if _, _, top := hdsWsSteps(def); top != def.Accent {
		t.Errorf("default dark: top %v, want --pill-hover %v", top, def.Accent)
	}
	sch := theme.Dark()
	sch.Accent = ui.Hex("#a3be8c")
	base, mid, top := hdsWsSteps(sch)
	if hi, lo := max(top.R, top.G, top.B), min(top.R, top.G, top.B); hi-lo > 16 {
		t.Errorf("scheme dark: top %v is tinted", top)
	}
	if base != sch.Card || mid != sch.Muted || int(top.R)+int(top.G)+int(top.B) <= int(mid.R)+int(mid.G)+int(mid.B) {
		t.Errorf("scheme dark: steps %v %v %v do not rise", base, mid, top)
	}
	lt := theme.Light()
	if b, m, tp := hdsWsSteps(lt); b != lt.Muted || m != lt.Accent || tp != lt.Card {
		t.Errorf("light changed: %v %v %v", b, m, tp)
	}
}
