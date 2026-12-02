package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A field flush with a page's side keeps its whole focus ring: a vertical
// scroller clipped the ring's outer 3px on the left ("这里被切边了", the
// provider's Search models field).
func TestScrollKeepsSideFocusRing(t *testing.T) {
	ring := ui.Hex("#ff0000")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Padding(20).Background(ui.Hex("#ffffff")).Children(func() {
			ui.Scroll(c.Key("s")).Width(200).Height(100).Children(func() {
				ui.Box(c).Height(30).Margin(20, 0, 0, 0).Background(ui.Hex("#ffffff")).FloatShadow(0, 0, 0, 3, ring)
			})
		})
	}, 260, 160)
	img := tt.Image()
	sc := float32(img.Bounds().Dx()) / 260
	for _, x := range []float32{18.5, 221.5} {
		px := img.RGBAAt(int(x*sc), int(55*sc))
		if px.R < 200 || px.G > 80 {
			t.Fatalf("ring at x=%v is %v, cut off by the scroller", x, px)
		}
	}
	// Above and below, the scroller still clips: content scrolls under it.
	if px := img.RGBAAt(int(100*sc), int(18*sc)); px.G < 200 {
		t.Fatalf("scroller let content out at its top: %v", px)
	}
}
