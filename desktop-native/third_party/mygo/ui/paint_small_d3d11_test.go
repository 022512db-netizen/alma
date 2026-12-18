//go:build windows

package ui

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/gpu/d3d11"
)

// On Windows' GPU renderer, the dots FillCircle draws between pixels and
// a picture a transform scales down come out as the CPU renderer draws
// them, which the tests that hold them to a supersampled drawing use: at
// 100% and 125% (alma patch, X: @enocxzlw).
func TestSmallDrawingsD3D11MatchRaster(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			// Fine lines, which sampling a twentieth of them breaks up.
			v := uint8(255)
			if (x+y)%9 < 2 || (x*x+y*y)%700 < 40 {
				v = 0
			}
			o := src.PixOffset(x, y)
			src.Pix[o], src.Pix[o+1], src.Pix[o+2], src.Pix[o+3] = v, v, v, 255
		}
	}
	b := NewBitmap(src)
	view := func(c *Context) {
		Box(c).Size(96, 48).Draw(func(pt *Painter, r Rect) {
			pt.Fill(r, RGB(255, 255, 255), 0)
			for i := 0; i < 24; i++ {
				f := float32(i)
				rad := 0.2 + 0.08*f
				pt.FillCircle(r.X+4+f*1.93, r.Y+6+float32(math.Sin(float64(f)))*3, rad, RGBA(20, 20, 20, 0.4+0.025*f))
			}
			pt.Transform(Scaling(36.0/512, 36.0/512), r.X+52.3, r.Y+6.6, func() {
				pt.ImageRegion(b, Rect{X: r.X + 52.3, Y: r.Y + 6.6, W: 512, H: 512}, Rect{X: r.X + 52.3, Y: r.Y + 6.6, W: 512, H: 512}, ImageOptions{})
			})
		})
	}
	for _, scale := range []float32{1, 1.25} {
		tt := NewTester(view, 96, 48)
		tt.SetScale(scale)
		tt.Frame()
		s := tt.h.last
		pix, stride, err := d3d11.RenderOffscreen(s)
		if err != nil {
			t.Skipf("no D3D11 device here: %v", err)
		}
		cpu := tt.Image()
		var sum float64
		n := 0
		for y := 0; y < s.Height; y++ {
			for x := 0; x < s.Width; x++ {
				g := float64(pix[y*stride+4*x+1])
				sum += math.Abs(g - float64(cpu.Pix[y*cpu.Stride+4*x+1]))
				n++
			}
		}
		d := sum / float64(n)
		t.Logf("%gx: D3D11 against the CPU renderer, mean |diff| %.3f", scale, d)
		if d > 1.5 {
			t.Errorf("%gx: D3D11 draws the small things %.3f off the CPU renderer", scale, d)
		}
	}
}
