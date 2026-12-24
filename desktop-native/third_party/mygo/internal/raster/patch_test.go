package raster_test

import (
	"bytes"
	"image"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// A patch holds the pixels the whole frame has there, wherever it lies.
func TestPatchDrawsWhatTheFrameHolds(t *testing.T) {
	scenes := map[string]*scene.Scene{
		"scene":       gputest.Scene(),
		"canvas":      gputest.CanvasScene(),
		"continuous":  gputest.ContinuousScene(),
		"opaque":      gputest.OpaqueScene(900, 700),
		"transformed": gputest.TransformedScene(),
		"perspective": gputest.PerspectiveScene(),
		"axis clip":   gputest.AxisClipScene(),
		"cards":       gputest.CardsScene(800, 600),
	}
	rng := rand.New(rand.NewPCG(4, 26))
	for name, s := range scenes {
		var d scene.Differ
		d.Reach = 2
		d.Diff(s)
		bounds := d.Bounds()
		whole := raster.NewImage(s.Width, s.Height)
		raster.Render(whole, s)
		var p raster.Patch
		drawn, asked := 0, 60
		for i := range asked {
			w, h := 1+rng.IntN(min(s.Width, 300)), 1+rng.IntN(min(s.Height, 200))
			at := image.Pt(rng.IntN(s.Width-w+1), rng.IntN(s.Height-h+1))
			if i == 0 {
				at = image.Pt(s.Width-w, s.Height-h) // up to the last pixel
			}
			area := image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
			if !raster.CanPatch(s, area, bounds) {
				continue
			}
			drawn++
			pix, stride := p.Draw(s, area, []image.Rectangle{area}, bounds)
			if len(pix) != stride*h {
				t.Fatalf("%s: a patch of %v has %d bytes of %d a row", name, area, len(pix), stride)
			}
			for y := range h {
				got := pix[y*stride:][:4*w]
				want := whole.Pix[(area.Min.Y+y)*whole.Stride+4*area.Min.X:][:4*w]
				if !bytes.Equal(got, want) {
					t.Fatalf("%s: row %d of the patch %v is not the frame's", name, y, area)
				}
			}
		}
		t.Logf("%s: %d of %d areas can be patches", name, drawn, asked)
		if drawn == 0 {
			t.Errorf("%s: no area can be a patch", name)
		}
		p.Release()
	}
}

func TestCanPatchRefuses(t *testing.T) {
	area := image.Rect(10, 10, 60, 60)
	at := scene.Rect{X: 20, Y: 20, W: 20, H: 20}
	away := scene.Rect{X: 200, Y: 200, W: 20, H: 20}
	img := func(w, h int) *scene.Image { return scene.NewImage(image.NewRGBA(image.Rect(0, 0, w, h))) }
	gone := img(20, 20)
	gone.Pix, gone.Restore = nil, func() []byte { t.Error("CanPatch read an image's file"); return nil }
	small, large := img(20, 20), img(20, 20)
	small.Pix, small.Restore, small.Decodes = nil, gone.Restore, 768*384
	large.Pix, large.Restore, large.Decodes = nil, gone.Restore, 4000*3000
	of := func(op scene.Op) *scene.Scene {
		return &scene.Scene{Width: 400, Height: 400, Clear: scene.Color{A: 255}, Ops: []scene.Op{op}}
	}
	for _, c := range []struct {
		name string
		op   scene.Op
		want bool
	}{
		{"a fill", scene.Op{Kind: scene.OpFill, Rect: at, Color: scene.Color{R: 255, A: 255}}, true},
		{"an image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: img(20, 20)}, true},
		{"a hole", scene.Op{Kind: scene.OpHole, Rect: at}, false},
		{"a hole elsewhere", scene.Op{Kind: scene.OpHole, Rect: away}, true},
		{"a blurred image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: img(20, 20), Blur: 4}, false},
		{"an image without its pixels", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: gone}, false},
		{"one whose file is small", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: small}, true},
		{"one whose file is large", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: large}, false},
		{"one elsewhere", scene.Op{Kind: scene.OpImage, Rect: away, Src: scene.Rect{W: 20, H: 20}, Image: gone}, true},
		{"a small canvas", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: scene.NewCanvas(20, 20)}, true},
		{"a large canvas", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: scene.NewCanvas(1000, 1000)}, false},
	} {
		s := of(c.op)
		var d scene.Differ
		d.Diff(s)
		if got := raster.CanPatch(s, area, d.Bounds()); got != c.want {
			t.Errorf("%s: CanPatch is %v", c.name, got)
		}
	}
	s := of(scene.Op{Kind: scene.OpFill, Rect: at})
	s.Width, s.Height = 2000, 2000
	var d scene.Differ
	d.Diff(s)
	if raster.CanPatch(s, image.Rect(0, 0, 1000, 1000), d.Bounds()) {
		t.Error("a patch can be larger than MaxPatch")
	}
}

// BenchmarkPatch draws a spinner's box of a window full of rows.
func BenchmarkPatch(b *testing.B) {
	s := gputest.RowsScene(2400, 1600, 50)
	var d scene.Differ
	d.Diff(s)
	var p raster.Patch
	defer p.Release()
	for _, c := range []struct {
		name string
		area image.Rectangle
	}{{"spinner", image.Rect(400, 900, 440, 940)}, {"row", image.Rect(20, 900, 560, 964)}, {"largest", image.Rect(400, 900, 400+512, 900+256)}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if !raster.CanPatch(s, c.area, d.Bounds()) {
					b.Fatal("not a patch")
				}
				p.Draw(s, c.area, []image.Rectangle{c.area}, d.Bounds())
			}
		})
	}
}
