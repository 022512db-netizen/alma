package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A dark base46 scheme's chosen rows are its grey, not its green (Discord:
// Alex, on Omarchy); Alma's own palettes keep their accent.
func TestPillHoverDarkScheme(t *testing.T) {
	b := map[string]string{
		"white": "#abb2bf", "black": "#1e222a", "darker_black": "#1b1f27", "black2": "#252931",
		"one_bg": "#282c34", "one_bg2": "#353b45", "one_bg3": "#373b43", "grey": "#42464e",
		"grey_fg2": "#606671", "blue": "#61afef", "green": "#98c379", "red": "#e06c75",
	}
	p := tcPaletteFrom(true, tcMap("dark", b))
	if got := pillHover(p); chromatic(got) || got == p.Muted {
		t.Fatalf("chosen row %v: want a grey a step past Muted %v", got, p.Muted)
	}
	for _, p := range []*theme.Palette{theme.For(true), theme.For(false), tcPaletteFrom(false, tcMap("light", b))} {
		if pillHover(p) != p.Accent {
			t.Errorf("neutral accent %v replaced by %v", p.Accent, pillHover(p))
		}
	}
}
