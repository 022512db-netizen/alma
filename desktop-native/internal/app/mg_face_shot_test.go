package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestFaceShot draws the subagent pill and a face on the light and dark
// themes, for a look (ALMA_SETTINGS_SHOTS=dir).
func TestFaceShot(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_SETTINGS_SHOTS not set")
	}
	for _, mode := range []string{"light", "dark"} {
		p := theme.Light()
		if mode == "dark" {
			p = theme.Dark()
		}
		ps := &hdcPaneSt{key: "p"}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Size(300, 160).Padding(20).Gap(20).Background(p.Background).Children(func() {
				ui.Row(c.Key("r1")).Children(func() { hdcSubagentPill(c, p, ps, 3, true, false) })
				ui.Row(c.Key("r2")).Gap(10).Children(func() {
					hdcFace(c, "a", 32, 0)
					hdcFace(c, "b", 64, 0)
				})
			})
		}, 300, 160)
		for i := 0; i < 10; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		var b bytes.Buffer
		png.Encode(&b, tt.Image())
		os.WriteFile(dir+"/face-"+mode+".png", b.Bytes(), 0o644)
	}
}

// The face lies over its drop shadow, not under it: a white cheek stays
// white on the light theme (it read 214 with the shadow over it).
func TestHdcFaceOverItsShadow(t *testing.T) {
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Size(200, 200).Padding(20).Background(p.Background).Children(func() {
			hdcFace(c, "b", 128, 0)
		})
	}, 200, 200)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	img := tt.Image()
	bright := 0
	for y := 40; y < 140; y++ {
		for x := 40; x < 140; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			if r>>8 >= 250 {
				bright++
			}
		}
	}
	if bright < 500 {
		t.Fatalf("only %d white pixels in the face: its shadow lies over it", bright)
	}
}
