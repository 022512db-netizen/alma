package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A picture wider than its strip keeps the Annotate pill in the part
// that shows, not at its own right edge out of sight.
func TestHdcPillRightStaysInTheVisiblePart(t *testing.T) {
	vp := ui.Rect{X: 100, Y: 0, W: 600, H: 220}
	cases := []struct {
		name string
		box  ui.Rect
		want float32
	}{
		{"fits", ui.Rect{X: 110, W: 300, H: 200}, 6.5},
		{"no strip", ui.Rect{X: 110, W: 900, H: 200}, 6.5},
		{"runs 310 past the strip", ui.Rect{X: 110, W: 900, H: 200}, 316.5},
		{"not laid out yet", ui.Rect{}, 6.5},
		{"scrolled so only its left edge shows", ui.Rect{X: 690, W: 900, H: 200}, 893.5},
	}
	for i, tc := range cases {
		v := vp
		if i == 1 {
			v = ui.Rect{}
		}
		if got := hdcPillRight(tc.box, v, 6.5); got != tc.want {
			t.Errorf("%s: right = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The step strip's picture, wider than the strip: rendered, its Annotate
// pill sits inside what the strip shows, at the strip's right edge.
func TestHdcImagePillInsideTheStrip(t *testing.T) {
	a, _ := liveApp()
	a.client = api.NewClient("http://127.0.0.1:1")
	img := image.NewRGBA(image.Rect(0, 0, 1800, 300))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src, err := ui.DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	const u = "http://127.0.0.1:1/wide.png"
	a.gw().thumbs[fmt.Sprintf("%s#%dx%d", u, hdcImgMaxPx, 400)] = &gwPic{src: src, w: 1800, h: 300}
	ps := &hdcPaneSt{key: "p", sel: &hdcSel{Backend: &herdr.ChatBackend{Base: "http://127.0.0.1:1"}}}
	var strip ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Light()
		ui.Column(c).Width(500).Padding(20).Children(func() {
			s := ui.ScrollHorizontal(c.Key("strip")).FillWidth()
			vp := s.Bounds()
			strip = vp
			s.Children(func() {
				ui.Row(c).Children(func() { a.hdcImage(c, p, ps, u, 200, vp) })
			})
		})
	}, 800, 400)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Move(100, 100)
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	r, ok := tt.Find("Annotate")
	if !ok || r.W <= 0 {
		t.Fatalf("no Annotate pill in sight: %+v", r) // clipped away, it has no size
	}
	if strip.W <= 0 || strip.W > 470 {
		t.Fatalf("strip = %+v, want the 460-wide column", strip)
	}
	if r.X+r.W > strip.X+strip.W || r.X < strip.X {
		t.Fatalf("pill %+v is outside the strip %+v", r, strip)
	}
	if gap := strip.X + strip.W - (r.X + r.W); gap > 12 {
		t.Fatalf("pill %+v is %v from the strip's right edge, want ~6.5", r, gap)
	}
}
