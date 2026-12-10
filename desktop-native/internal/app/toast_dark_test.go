package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A dark theme's toast is its popover, not pure black (Discord: Kotori0629).
func TestToastDarkUsesPopover(t *testing.T) {
	p := theme.Dark()
	bg, border, fg, _ := sonnerColors(p)
	if bg != p.Popover || border != p.Border || fg != p.PopoverForeground {
		t.Fatalf("dark toast %v %v %v, want the popover's", bg, border, fg)
	}
	if bg, _, _, _ := sonnerColors(theme.Light()); bg != ui.Hex("#ffffff") {
		t.Fatalf("light toast %v", bg)
	}
}
