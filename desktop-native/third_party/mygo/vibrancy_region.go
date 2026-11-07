package mygo

import "github.com/egoist/mygo/internal/platform"

// VibrancyRegion is the part of a window its material (Vibrancy) shows in,
// in DIPs from the top-left corner of its content: a card floating in a
// clear window, say, frosted as the system frosts a popover.
type VibrancyRegion struct {
	X, Y, Width, Height float64
	// Radius rounds the region's corners, 0 for square ones.
	Radius float64
	// Opacity fades the material, as the card it is behind fades in and
	// out; 0 hides it.
	Opacity float64
}

// SetVibrancyRegion cuts the window's material to r, or shows it over the
// whole window again for nil. It moves with no animation of its own, so
// a caller animating a card sets it each frame, to where the card is.
// Only macOS cuts it: elsewhere the material is the window's backdrop and
// covers all of it.
func (w *Window) SetVibrancyRegion(r *VibrancyRegion) {
	reg := platform.VibrancyRegion{Whole: true, Opacity: 1}
	if r != nil {
		reg = platform.VibrancyRegion{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height, Radius: r.Radius, Opacity: r.Opacity}
	}
	w.do(func(n platform.Window) {
		if rn, ok := n.(platform.VibrancyRegioner); ok {
			rn.SetVibrancyRegion(reg)
		}
	})
}
