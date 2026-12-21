package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func lgLum(img image.Image, x, y int) float64 {
	r, g, b, _ := img.At(x, y).RGBA()
	lin := func(v uint32) float64 {
		c := float64(v) / 0xffff
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// Discord (Freedom): the formation picked, and the view (Squad, Barracks,
// Bases), read dark on dark: Selected painted the theme's accent over the
// segmented control's pill. The label stands out from its own fill, light
// and dark.
func TestLegionSegmentReadable(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	for name, p := range map[string]*theme.Palette{"light": theme.Light(), "dark": theme.Dark()} {
		var sq map[string]any
		if err := json.Unmarshal([]byte(lgFakeSquad), &sq); err != nil {
			t.Fatal(err)
		}
		sq["scaffold"] = nil
		srv := httptest.NewServer(&lgGridServer{squad: sq})
		a := New()
		posted := make(chan func(), 64)
		a.post = func(fn func()) { posted <- fn }
		a.client = api.NewClient(srv.URL)
		a.sb.workspaces = []api.Workspace{{ID: "p1", Path: "/x/alma", Name: "alma"}}
		a.lg().place = "p1"
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(p.UI())
			ui.Column(c).Width(900).Height(900).Background(p.Background).Children(func() {
				a.lgPage(c, p)
			})
		}, 900, 900)
		tt.SetDark(p.Dark)
		deadline := time.After(5 * time.Second)
		for !tt.HasText("Dune") {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatalf("%s: timed out waiting for the squad", name)
			case <-time.After(5 * time.Millisecond):
			}
			tt.Frame()
		}
		for range 3 {
			tt.Advance(400 * time.Millisecond)
			tt.Frame()
		}
		img := tt.Image()
		if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, img)
			_ = os.WriteFile(filepath.Join(dir, "legion-squad-"+name+".png"), b.Bytes(), 0o644)
		}
		sc := float64(img.Bounds().Dx()) / 900
		for _, label := range []string{"Squad", "Pincer"} {
			// The segment (its button) and its words (the text in it).
			var seg, words ui.Rect
			for _, r := range tt.FindAll(label) {
				if r.H > seg.H {
					seg = r
				}
				if words.W == 0 || r.W < words.W {
					words = r
				}
			}
			if seg.H == 0 || words.W >= seg.W {
				t.Fatalf("%s: no %q segment with words in it", name, label)
			}
			// The fill at the segment's edge, and the words' ink farthest from it.
			x0, y0 := int((float64(seg.X)+3)*sc), int((float64(seg.Y)+float64(seg.H)/2)*sc)
			bg := lgLum(img, x0, y0)
			ink := bg
			for x := int(float64(words.X) * sc); x < int(float64(words.X+words.W)*sc); x++ {
				for y := int(float64(words.Y) * sc); y < int(float64(words.Y+words.H)*sc); y++ {
					if l := lgLum(img, x, y); math.Abs(l-bg) > math.Abs(ink-bg) {
						ink = l
					}
				}
			}
			ratio := (math.Max(bg, ink) + 0.05) / (math.Min(bg, ink) + 0.05)
			if ratio < 4.5 {
				t.Errorf("%s: %q reads at %.2f:1 on its fill", name, label, ratio)
			}
		}
		a.cancel()
		srv.Close()
	}
}
