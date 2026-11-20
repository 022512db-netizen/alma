package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The Win98 trail, the app-shot fly and the permission overlay are
// see-through windows over the desktop. Their Content root paints the
// theme's background unless it is made transparent: the display-sized trail
// overlay then showed as a blank white page behind the dragged window.
func TestGwmOverlaysClear(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 30))
	draw.Draw(src, src.Bounds(), &image.Uniform{color.RGBA{0, 0, 128, 255}}, image.Point{}, draw.Src)
	trail := &gwmTrail{
		origin: mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: 150},
		img:    ui.NewBitmap(src),
		stamps: []mygo.Rectangle{{X: 100, Y: 80, Width: 40, Height: 30}},
	}
	empty := &gwmTrail{}
	for name, view := range map[string]func(*ui.Context){
		"trail":       trail.draw,
		"trail-empty": empty.draw,
		"fly":         gwmFlyView,
	} {
		img := ui.Render(view, 200, 150, 1)
		if a := img.RGBAAt(10, 10).A; a != 0 {
			t.Errorf("%s: pixel outside any stamp has alpha %d, want 0 (the theme's background shows)", name, a)
		}
	}
	img := ui.Render(trail.draw, 200, 150, 1)
	if c := img.RGBAAt(120, 95); c.A != 255 || c.B < 100 {
		t.Errorf("trail: stamp pixel = %v, want the stamped window", c)
	}
}
