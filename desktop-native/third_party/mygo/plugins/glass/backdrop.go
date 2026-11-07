package glass

import "github.com/egoist/mygo/ui"

// Element.BackdropBlur is the blur, unmasked, under the element's own
// background.
func init() {
	ui.RegisterBackdropBlur(func(p *ui.Painter, box ui.Rect, radii [4]float32, sigma float32) {
		paintBlur(p, box, radii, Blur{Radius: sigma})
	})
}
