package app

import "github.com/egoist/mygo/ui"

// n1DlgShadow is 0fc4d00f's dialog shadow, for Dialog and AlertDialog
// panels alike: shadow-[0_8px_24px_-8px_rgba(0,0,0,0.14)], 0.4 in dark
// (was shadow-2xl / shadow-lg). It returns Shadow's arguments, so a call
// site reads panel.Shadow(n1DlgShadow(p.Dark)); the ignored colours keep
// a site's old shadow variable in use.
func n1DlgShadow(dark bool, _ ...ui.Color) (x, y, blur, spread float32, c ui.Color) {
	a := float32(0.14)
	if dark {
		a = 0.4
	}
	return 0, 8, 24, -8, ui.RGBA(0, 0, 0, a)
}
