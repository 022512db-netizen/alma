package raster_test

import (
	"bytes"
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// TestBorderDamagesItsRing: a box of which only the border changes, a
// light going around a field, damages its sides and not what it holds, and
// everything that changed is damaged.
func TestBorderDamagesItsRing(t *testing.T) {
	rng := rand.New(rand.NewPCG(4, 26))
	white := scene.Color{R: 255, G: 255, B: 255, A: 255}
	narrow := 0
	for i := range 200 {
		scale := []float32{1, 1.25, 1.5, 2}[rng.IntN(4)]
		op := scene.Op{
			Kind: scene.OpFill,
			Rect: scene.Rect{X: 8 + 20*rng.Float32(), Y: 8 + 20*rng.Float32(), W: 60 + 300*rng.Float32(), H: 30 + 120*rng.Float32()},
			// Up to a pill.
			Continuous: rng.IntN(2) == 0, Border: scene.Uniform(scale * float32(1+rng.IntN(3))),
			BorderColor: white, Opacity: 1,
		}
		for k := range op.Radii {
			op.Radii[k] = scale * 24 * rng.Float32()
		}
		if rng.IntN(4) == 0 {
			op.Border[rng.IntN(4)] = 0
		}
		if rng.IntN(2) == 0 {
			op.Color = scene.Color{R: 40, G: 40, B: 44, A: 255}
		}
		if rng.IntN(5) == 0 {
			op.Dashed = true
		}
		paint, light, turn := rng.IntN(3) > 0, rng.IntN(2) == 0, 7*rng.Float32()
		of := func(turn float32, c scene.Color) *scene.Scene {
			s := &scene.Scene{Width: 420, Height: 220, Clear: scene.Color{R: 20, G: 20, B: 22, A: 255}}
			o := op
			if paint {
				o.BorderPaint, o.Paint = true, scene.PaintConic
				o.Gradient = [4]float32{o.Rect.X + o.Rect.W/2, o.Rect.Y + o.Rect.H/2, turn, 0}
				s.Stops = append(s.Stops, scene.Stop{Color: c}, scene.Stop{Color: scene.Color{R: 255, A: 255}, At: 0.6}, scene.Stop{Color: c, At: 1})
				if light {
					// Most of the turn is one color.
					s.Stops = append(s.Stops[:0], scene.Stop{Color: white, At: 0.1}, scene.Stop{Color: scene.Color{R: 255, A: 255}, At: 0.3}, scene.Stop{Color: white, At: 0.4}, scene.Stop{Color: white, At: 0.9})
				}
				o.Stops = [2]int32{0, int32(len(s.Stops))}
			} else {
				o.BorderColor = c
			}
			s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 420, H: 220}, Color: scene.Color{R: 30, G: 34, B: 40, A: 255}, Opacity: 1}, o)
			return s
		}
		a, b := of(1, white), of(2.5, scene.Color{G: 200, B: 90, A: 200})
		if light {
			a, b = of(turn, white), of(turn+0.6*rng.Float32()-0.1, scene.Color{G: 200, B: 90, A: 200})
		}
		var d scene.Differ
		d.Reach = 1
		d.Diff(a)
		d.Remember(a)
		damage, ok := d.Diff(b)
		if !ok || len(damage) == 0 {
			t.Fatalf("%d: a border that changed damages %v, %v", i, damage, ok)
		}
		whole := d.Bounds()[1]
		pixels := 0
		for k, r := range damage {
			pixels += r.Dx() * r.Dy()
			if !r.In(whole) {
				t.Fatalf("%d: damage %v outside the box %v", i, r, whole)
			}
			for _, q := range damage[:k] {
				if q.Overlaps(r) {
					t.Fatalf("%d: damage %v overlaps %v", i, r, q)
				}
			}
		}
		if pixels*2 < whole.Dx()*whole.Dy() {
			narrow++
		}
		was, now := raster.NewImage(420, 220), raster.NewImage(420, 220)
		raster.Render(was, a)
		raster.Render(now, b)
		for y := range 220 {
			for x := range 420 {
				o := y*was.Stride + 4*x
				if [4]byte(was.Pix[o:]) == [4]byte(now.Pix[o:]) {
					continue
				}
				in := false
				for _, r := range damage {
					in = in || image.Pt(x, y).In(r)
				}
				if !in {
					t.Fatalf("%d: pixel %d,%d changed outside the damage %v of %+v", i, x, y, damage, op)
				}
			}
		}
	}
	t.Logf("%d of 200 boxes damaged less than half of themselves", narrow)
	if narrow < 60 {
		t.Errorf("only %d of 200 boxes damaged less than half of themselves", narrow)
	}
}

// A box that changes in another way too is damaged whole, and what changes
// inside it stays apart from the sides it doesn't meet.
func TestBorderWithMoreDamagesTheBox(t *testing.T) {
	op := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 20, Y: 20, W: 300, H: 100}, Radii: scene.Uniform(12), Border: scene.Uniform(1), BorderColor: scene.Color{R: 255, A: 255}, Opacity: 1}
	dot := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 100, Y: 60, W: 8, H: 8}, Color: scene.Color{G: 255, A: 255}, Opacity: 1}
	of := func(ops ...scene.Op) *scene.Scene {
		return &scene.Scene{Width: 400, Height: 200, Clear: scene.Color{A: 255}, Ops: ops}
	}
	box := []image.Rectangle{image.Rect(19, 19, 321, 121)}
	left, right := image.Rect(19, 19, 34, 121), image.Rect(306, 19, 321, 121)
	top, bottom := image.Rect(34, 19, 306, 22), image.Rect(34, 118, 306, 121)
	for name, c := range map[string]struct {
		change func(a, b *scene.Op)
		want   []image.Rectangle
	}{
		"border":  {func(_, _ *scene.Op) {}, []image.Rectangle{left, right, top, bottom}},
		"color":   {func(a, _ *scene.Op) { a.Color = scene.Color{B: 255, A: 255} }, box},
		"width":   {func(a, _ *scene.Op) { a.Border = scene.Uniform(2) }, box},
		"radius":  {func(a, _ *scene.Op) { a.Radii = scene.Uniform(10) }, box},
		"opacity": {func(a, _ *scene.Op) { a.Opacity = 0.5 }, box},
		"inside":  {func(_, b *scene.Op) { b.Color = scene.Color{R: 9, A: 255} }, []image.Rectangle{image.Rect(99, 59, 109, 69), left, right, top, bottom}},
		"caret":   {func(_, b *scene.Op) { b.Rect.X = 30 }, []image.Rectangle{image.Rect(99, 59, 109, 69), image.Rect(19, 19, 39, 121), right, image.Rect(39, 19, 306, 22), image.Rect(39, 118, 306, 121)}},
	} {
		var d scene.Differ
		d.Reach = 1
		s := of(op, dot)
		d.Diff(s)
		d.Remember(s)
		a, b := op, dot
		a.BorderColor = scene.Color{B: 255, A: 255}
		c.change(&a, &b)
		damage, ok := d.Diff(of(a, b))
		if !ok || !slices.Equal(damage, c.want) {
			t.Errorf("%s: damaged %v, want %v", name, damage, c.want)
		}
	}
}

// fieldScene is a composer at 2x whose edge a light goes around, turned by
// turn, with four rows of the page behind it.
func fieldScene(turn float32) *scene.Scene {
	b, acc := scene.Color{R: 51, G: 51, B: 57, A: 255}, scene.Color{R: 198, G: 200, B: 206, A: 255}
	faint := acc
	faint.A = 115
	field := scene.Rect{X: 952, Y: 1580, W: 1496, H: 194}
	return &scene.Scene{
		Width: 2880, Height: 1800, Clear: scene.Color{R: 20, G: 20, B: 22, A: 255},
		Ops: []scene.Op{
			{Kind: scene.OpFill, Rect: scene.Rect{W: 2880, H: 1800}, Color: scene.Color{R: 24, G: 24, B: 27, A: 255}, Opacity: 1},
			{Kind: scene.OpFill, Rect: field, Radii: scene.Uniform(32.5), Continuous: true, Color: scene.Color{R: 26, G: 26, B: 30, A: 255}, Opacity: 1},
			{Kind: scene.OpFill, Rect: field, Radii: scene.Uniform(32.5), Continuous: true, Border: scene.Uniform(2), BorderColor: scene.Color{R: 255, G: 255, B: 255, A: 255},
				BorderPaint: true, Paint: scene.PaintConicOklab, Gradient: [4]float32{1700, 1677, turn, 0}, Stops: [2]int32{0, 6}, Opacity: 1},
		},
		Stops: []scene.Stop{{Color: b}, {Color: b, At: 0.6}, {Color: faint, At: 0.72}, {Color: acc, At: 0.8}, {Color: faint, At: 0.88}, {Color: b, At: 1}},
	}
}

// ringOf returns the sides of the field's border, each a patch.
func ringOf(t testing.TB) []image.Rectangle {
	was, now := fieldScene(1), fieldScene(1)
	now.Ops[2].BorderColor.A = 90
	var d scene.Differ
	d.Reach = 2
	d.Diff(was)
	d.Remember(was)
	ring, ok := d.Diff(now)
	if !ok || len(ring) != 4 {
		t.Fatalf("the border of the field damages %v, %v", ring, ok)
	}
	return ring
}

// TestLightDamagesItsArc: a light going around a field damages what it
// passes over, and patches that draw only that hold the whole frame's
// pixels all the way round.
func TestLightDamagesItsArc(t *testing.T) {
	var d scene.Differ
	d.Reach = 2
	ring := ringOf(t)
	patches := make([]raster.Patch, len(ring))
	whole := 0
	for _, r := range ring {
		whole += r.Dx() * r.Dy()
	}
	was := fieldScene(0)
	d.Diff(was)
	d.Remember(was)
	img := raster.NewImage(was.Width, was.Height)
	const steps = 60
	drawn := 0
	for i := range steps {
		// Past a turn's end, where the angle starts over.
		s := fieldScene(float32((i*7)%steps) / steps * 2 * math.Pi)
		if i%5 > 0 {
			s = fieldScene(was.Ops[2].Gradient[2] + 0.05)
		}
		damage, ok := d.Diff(s)
		if !ok {
			t.Fatal("everything may have changed")
		}
		if i%5 > 0 {
			for _, r := range damage {
				drawn += r.Dx() * r.Dy()
			}
		}
		raster.Render(img, s)
		for k := range patches {
			pix, stride := patches[k].Draw(s, ring[k], damage, d.Bounds())
			for y := range ring[k].Dy() {
				if !bytes.Equal(pix[y*stride:][:stride], img.Pix[(ring[k].Min.Y+y)*img.Stride+4*ring[k].Min.X:][:stride]) {
					t.Fatalf("step %d: row %d of the patch %v is not the frame's; damage %v", i, y, ring[k], damage)
				}
			}
		}
		d.Remember(s)
		was = s
	}
	each := drawn / (steps * 4 / 5)
	t.Logf("a frame of the light draws %d pixels of the border's %d", each, whole)
	if each*2 > whole {
		t.Errorf("a frame of the light draws %d pixels of the border's %d", each, whole)
	}
}

// BenchmarkPatchRing draws a frame of a turn of the light, 180 of them.
func BenchmarkPatchRing(b *testing.B) {
	var d scene.Differ
	d.Reach = 2
	ring := ringOf(b)
	patches := make([]raster.Patch, len(ring))
	pixels, i := 0, 0
	for b.Loop() {
		s := fieldScene(float32(i%180) / 180 * 2 * math.Pi)
		damage, _ := d.Diff(s)
		for k := range patches {
			patches[k].Draw(s, ring[k], damage, d.Bounds())
		}
		for _, r := range damage {
			pixels += r.Dx() * r.Dy()
		}
		d.Remember(s)
		i++
	}
	b.ReportMetric(float64(pixels)/float64(i), "pixels")
}
