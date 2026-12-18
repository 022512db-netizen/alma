package app

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The small animated drawings, at 100% and 125% display scaling, look as
// they would drawn large and shrunk: no dot snapped to whole pixels, no
// art sampled far above its size (X: @enocxzlw, Windows at 100%).
// $ALMA_BLUR_SHOTS keeps zoomed crops of what they look like.

// blurSave writes crop of img, zoom times larger in squares of its pixels.
func blurSave(name string, img image.Image, crop image.Rectangle, zoom int) {
	dir := os.Getenv("ALMA_BLUR_SHOTS")
	if dir == "" {
		return
	}
	crop = crop.Intersect(img.Bounds())
	out := image.NewRGBA(image.Rect(0, 0, crop.Dx()*zoom, crop.Dy()*zoom))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			out.Set(x, y, img.At(crop.Min.X+x/zoom, crop.Min.Y+y/zoom))
		}
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		return
	}
	_ = png.Encode(f, out)
	_ = f.Close()
}

// blurShrink box-filters img k times smaller: what it would show drawn k
// times larger and shrunk, the reference a small drawing should match.
func blurShrink(img *image.RGBA, k int) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()/k, b.Dy()/k))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			var s [4]int
			for j := 0; j < k; j++ {
				for i := 0; i < k; i++ {
					o := img.PixOffset(b.Min.X+x*k+i, b.Min.Y+y*k+j)
					for c := 0; c < 4; c++ {
						s[c] += int(img.Pix[o+c])
					}
				}
			}
			n := k * k
			out.SetRGBA(x, y, color.RGBA{uint8(s[0] / n), uint8(s[1] / n), uint8(s[2] / n), uint8(s[3] / n)})
		}
	}
	return out
}

// blurDiff is the mean absolute difference of the two images' grays over
// r, 0 to 255.
func blurDiff(a, b *image.RGBA, r image.Rectangle) float64 {
	var s float64
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			pa, pb := a.RGBAAt(x, y), b.RGBAAt(x, y)
			s += math.Abs(float64(pa.G) - float64(pb.G))
			n++
		}
	}
	return s / float64(n)
}

// blurRender draws view at scale and returns the frame, the Tester's
// clock standing still so that every scale shows the same moment.
func blurRender(tt *ui.Tester, scale float32) *image.RGBA {
	tt.SetScale(scale)
	tt.Frame()
	src := tt.Image()
	out := image.NewRGBA(src.Bounds())
	copy(out.Pix, src.Pix)
	return out
}

var blurOrbs = []struct {
	name  string
	paint func(pt *ui.Painter, r ui.Rect, dark bool, tick time.Duration)
}{
	{"thinking", cvOrbDraw},
	{"following", w5OrbitsDraw},
	{"memory", y2OrbPainters[y2OrbSearchingMemory]},
	{"skills", y2OrbPainters[y2OrbChoosingSkills]},
	{"tools", y2OrbPainters[y2OrbChoosingTools]},
	{"compacting", y2OrbPainters[y2OrbCompacting]},
}

// TestOrbDotsMatchSupersampled: the loading orbs' dots at 100% and 125%
// are the orb drawn 8 times larger and shrunk, near enough, wherever the
// orb sits on the pixel grid — not dots grown or dropped to whole pixels,
// which shows a 16px orb as a smudge of specks.
func TestOrbDotsMatchSupersampled(t *testing.T) {
	const size, n = 16.25, 4
	for _, o := range blurOrbs {
		view := func(c *ui.Context) {
			ui.Box(c).Size(n*28+8, 32).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, ui.RGB(255, 255, 255), 0)
				for i := 0; i < n; i++ {
					// A quarter of a pixel further off the grid each.
					o.paint(pt, ui.Rect{X: r.X + 6 + float32(i)*28.25, Y: r.Y + 7.4, W: size, H: size}, false, p3ClockTick)
				}
			})
		}
		tt := ui.NewTester(view, n*28+8, 32)
		tt.Advance(1234 * time.Millisecond)
		for _, scale := range []float32{1, 1.25} {
			// 8 times larger at 1x, 4 at 1.25 (5x): whole pixels either way.
			k := 8
			if scale != 1 {
				k = 4
			}
			big := blurRender(tt, scale*float32(k))
			small := blurRender(tt, scale)
			ref := blurShrink(big, k)
			tag := fmt.Sprintf("%s-%gx", o.name, scale)
			blurSave("orb-"+tag, small, small.Bounds(), 8)
			blurSave("orb-"+tag+"-ref", ref, ref.Bounds(), 8)
			// Snapped to whole pixels the dots were 1.3 to 4 off; drawn
			// where they are, with the ink they have, under 0.5.
			d := blurDiff(small, ref, small.Bounds().Intersect(ref.Bounds()))
			t.Logf("%s: mean |diff| from supersampled %.2f", tag, d)
			if d > 1 {
				t.Errorf("%s: %.2f from the orb drawn large and shrunk, want under 1", tag, d)
			}
		}
	}
}

// TestMascotMatchesSupersampled: her picture, 1254px drawn at 55, is
// smooth at 100% and 125%, as shrunk from a large drawing — not sampled
// from the full-size art, which shows her lines jagged and broken.
func TestMascotMatchesSupersampled(t *testing.T) {
	if !mascotLoad() {
		t.Fatal("mascot art did not load")
	}
	var m *mascotState
	const size = sbMascotSize * (1 + sbMascotGrow)
	view := func(c *ui.Context) {
		if m == nil {
			m = newMascotState(c.Now())
		}
		ui.Box(c).Size(72, 72).Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(r, ui.RGB(255, 255, 255), 0)
			m.paint(pt, ui.Rect{X: r.X + 8.3, Y: r.Y + 8.6, W: size, H: size}, ui.Hex("#e9e9ee"))
		})
	}
	tt := ui.NewTester(view, 72, 72)
	for _, scale := range []float32{1, 1.25} {
		k := 8
		if scale != 1 {
			k = 4
		}
		big := blurRender(tt, scale*float32(k))
		small := blurRender(tt, scale)
		ref := blurShrink(big, k)
		tag := fmt.Sprintf("%gx", scale)
		blurSave("mascot-"+tag, small, small.Bounds(), 6)
		blurSave("mascot-"+tag+"-ref", ref, ref.Bounds(), 6)
		// Sampled from the 1254px art she was 6.5 to 8.3 off; from a
		// level of it, 2.5.
		d := blurDiff(small, ref, small.Bounds().Intersect(ref.Bounds()))
		t.Logf("mascot %s: mean |diff| from supersampled %.2f", tag, d)
		if d > 4 {
			t.Errorf("mascot %s: %.2f from her drawn large and shrunk, want under 4", tag, d)
		}
	}
}

// TestRingCentredOnPixels: a small ring, as the composer's context
// gauge, laid out between pixels, is drawn about a corner of them, the
// same on every side — not smeared over a third pixel on one.
func TestRingCentredOnPixels(t *testing.T) {
	for _, scale := range []float32{1, 1.25} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(24, 24).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, ui.RGB(255, 255, 255), 0)
				ring(pt, r.X+11.886, r.Y+11.694, 5, 0, 360, ui.RGB(0, 0, 0))
			})
		}, 24, 24)
		img := blurRender(tt, scale)
		// The ring's ink, weighed: its centre is the ring's.
		var sx, sy, sw float64
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				w := float64(255-img.RGBAAt(x, y).G) / 255
				sx, sy, sw = sx+w*(float64(x)+0.5), sy+w*(float64(y)+0.5), sw+w
			}
		}
		cx, cy := sx/sw, sy/sw
		if math.Abs(cx-math.Round(cx)) > 0.05 || math.Abs(cy-math.Round(cy)) > 0.05 {
			t.Errorf("%gx: the ring is drawn about (%.3f, %.3f), between pixels", scale, cx, cy)
		}
	}
}

// TestComposerGaugeShots keeps crops of the composer's context gauge in a
// window as the report's (1184 wide), at 100% and 125%, in $ALMA_BLUR_SHOTS.
func TestComposerGaugeShots(t *testing.T) {
	if os.Getenv("ALMA_BLUR_SHOTS") == "" {
		t.Skip("ALMA_BLUR_SHOTS unset")
	}
	a, tt := narrowApp(t, 1184, false)
	a.ctxUsage["t1"] = &api.ContextUsage{UsagePercent: 81, TotalTokens: 103700, ContextWindow: 128000}
	a.ctxKey = "t1|" + a.pickModel()
	for _, scale := range []float32{1, 1.25} {
		tt.SetScale(scale)
		narrowSettle(tt)
		pct := narrowFind(t, tt, "81%")
		// The ring's box, 14 wide, sits 3.2 before the figure.
		cx, cy := pct.X-3.2-7, pct.Y+pct.H/2
		t.Logf("%gx: ring laid out about (%.3f, %.3f), device (%.3f, %.3f)", scale, cx, cy, cx*scale, cy*scale)
		c := image.Rect(int((cx-10)*scale), int((cy-10)*scale), int((pct.X+pct.W+4)*scale), int((cy+10)*scale))
		blurSave(fmt.Sprintf("gauge-%gx", scale), tt.Image(), c, 12)
	}
}
