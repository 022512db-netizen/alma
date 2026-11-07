package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// dnAgDark picks an AgentsSettings hero color: light, or its dark: variant
// (the hero's border-white/10, bg-white/5, text-white/NN classes).
func dnAgDark(p *theme.Palette, light, dark ui.Color) ui.Color {
	if p.Dark {
		return dark
	}
	return light
}

// dnAgW is white at alpha a, the hero's dark:*-white/NN.
func dnAgW(a float32) ui.Color { return ui.RGBA(255, 255, 255, a) }
