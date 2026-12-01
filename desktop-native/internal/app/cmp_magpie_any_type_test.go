package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A provider added by hand as "openai" with Magpie's gateway as its base
// URL drew OpenAI's knot in the model picker's header and chip. The server
// now names Magpie's mark for it (providerIconOf), and the mark draws for
// any type: the chip and the open picker look as the Magpie preset's do.
func TestCmpMagpieMarkAnyType(t *testing.T) {
	logo := func(ptype string, open bool) (image.Image, ui.Rect) {
		a, ts := liveApp()
		ico := provMagpieIconID
		a.cmp.models = []api.CmpModel{{ProviderID: "mg", ProviderName: "magpie", ProviderType: ptype, ProviderIcon: &ico,
			ID: "auto/deepseek-flash", Name: "auto/deepseek-flash"}}
		ts.data.Model = "mg:auto/deepseek-flash"
		tt := ui.NewTester(a.View, 1200, 700)
		for i := 0; i < 4; i++ {
			tt.Frame()
			tt.Advance(500e6)
		}
		tt.Frame()
		chip, ok := tt.Find("Model: auto/deepseek-flash")
		if !ok {
			t.Fatalf("no model chip; texts: %q", tt.Texts())
		}
		if open {
			tt.ClickAt(chip.X+chip.W/2, chip.Y+chip.H/2)
			for i := 0; i < 4; i++ {
				tt.Frame()
				tt.Advance(300e6)
			}
			tt.Frame()
			if hs := tt.FindAll("magpie"); len(hs) == 0 {
				t.Errorf("the open picker has no magpie header; texts: %q", tt.Texts())
			}
		}
		if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" && open {
			var b bytes.Buffer
			png.Encode(&b, tt.Image())
			os.WriteFile(dir+"/picker-magpie-"+ptype+".png", b.Bytes(), 0o644)
		}
		return tt.Image(), chip
	}
	want, r := logo("custom", false)
	got, _ := logo("openai", false)
	s := want.Bounds().Dx() / 1200
	for y := int(r.Y) * s; y < int(r.Y+r.H)*s; y++ {
		for x := int(r.X) * s; x < int(r.X+9.7+iconSize+1)*s; x++ {
			if want.At(x, y) != got.At(x, y) {
				t.Fatalf("openai-type Magpie chip logo differs from the preset's at %d,%d", x, y)
			}
		}
	}
	logo("openai", true)
}
