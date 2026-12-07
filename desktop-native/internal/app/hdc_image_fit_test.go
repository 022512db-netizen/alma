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

// A wide screenshot in a message is scaled down whole to the column's
// width: 1800×300 at 220 tall would be 1320 wide and run out past the
// chat's left edge (the column is end-aligned, as a user bubble is).
func TestHdcImageColFitsTheColumn(t *testing.T) {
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
	a.gw().thumbs[fmt.Sprintf("%s#%dx%d", u, hdcImgMaxPx, 440)] = &gwPic{src: src, w: 1800, h: 300}
	ps := &hdcPaneSt{key: "p", sel: &hdcSel{Backend: &herdr.ChatBackend{Base: "http://127.0.0.1:1"}}}
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Light()
		ui.Column(c).Width(500).Padding(20).Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.End).Padding(0, 0, 0, 39).Children(func() {
				ui.Text(c, "above")
				a.hdcImageCol(c, p, ps, u, 220)
				ui.Text(c, "below")
			})
		})
	}, 800, 600)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	above, ok1 := tt.Find("above")
	below, ok2 := tt.Find("below")
	if !ok1 || !ok2 {
		t.Fatal("texts not laid out")
	}
	// The column is 500-40-39 = 421 wide: the picture 421 wide, 421/6 tall.
	h := below.Y - (above.Y + above.H)
	if want := float32(421) / 6; h < want-2 || h > want+2 {
		t.Fatalf("picture is %v tall, want ~%v (the column's width at 6:1)", h, want)
	}
}
