package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A base46 dark theme sets Accent to its green; a switch that is off must
// stay grey there, or off reads as on (Discord: Been).
func TestMgSwitchOffIgnoresThemeAccent(t *testing.T) {
	p := theme.Dark()
	p.Accent = ui.Hex("#98c379")
	off := mgSwitchOff(p)
	if off == p.Accent {
		t.Fatalf("off track is the theme accent %v", off)
	}
	if d := int(off.G) - int(off.R); d > 4 || d < -4 {
		t.Fatalf("off track %v is tinted, want a grey", off)
	}
	if off == p.Foreground {
		t.Fatalf("off track is the on color")
	}
	if l := theme.Light(); mgSwitchOff(l) != l.Border {
		t.Fatalf("light off track = %v, want --line %v", mgSwitchOff(l), l.Border)
	}
}
