package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hoverFill is a ghost or outline control's hover surface (shadcn
// `hover:bg-accent`). A dark theme's accent is its green (base46 `green`,
// One Dark #98c379), which turned every hovered button green, so dark
// themes hover on Muted, as menus already do; a light theme's accent is a
// neutral grey and stays.
func hoverFill(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Muted
	}
	return p.Accent
}

// hoverText is the text on hoverFill.
func hoverText(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Foreground
	}
	return p.AccentForeground
}
