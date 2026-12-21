package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// The face's drop-shadow-[0_0.5px_1.5px_rgba(0,0,0,0.16)]: CSS's
// drop-shadow follows the picture's own outline, not its box, so it is the
// face's silhouette, black at 16%, blurred by sigma 0.75 DIPs, drawn half a
// DIP below it. Made once per face and size, on the CPU.

const (
	hdcShadowSigma = .75 // drop-shadow's 1.5px blur radius, halved
	hdcShadowDy    = .5
	hdcShadowAlpha = .16
)

var (
	hdcShadowMu   sync.Mutex
	hdcShadowImgs = map[string]hdcShadowImg{}
)

type hdcShadowImg struct {
	src ui.ImageSource
	pad float32 // DIPs it reaches past the face each way
}

// hdcFaceShadowAt is hdcFaceShadow for a face that changes as it paints:
// the shadow of the face nameAt gives at the frame painting, in the box
// that of name (the face at the build) takes.
func hdcFaceShadowAt(c *ui.Context, name string, size float32, nameAt func(time.Time) string) {
	if ui.FlatShadows {
		return
	}
	sh := hdcShadowOf(name, size)
	if sh.src == nil {
		return
	}
	ui.Box(c.Key("shadow")).Absolute().Left(-sh.pad).Top(-sh.pad+hdcShadowDy).Size(size+2*sh.pad, size+2*sh.pad).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			at := hdcShadowOf(nameAt(p.Now()), size)
			if at.src == nil {
				return
			}
			if at.pad != sh.pad {
				// Around the face's box as this one's is.
				fx, fy := r.X+sh.pad, r.Y+sh.pad-hdcShadowDy
				r = ui.Rect{X: fx - at.pad, Y: fy - at.pad + hdcShadowDy, W: size + 2*at.pad, H: size + 2*at.pad}
			}
			p.Image(at.src, r, ui.FillBox)
		})
}

func hdcShadowOf(name string, size float32) hdcShadowImg {
	key := name + "@" + strconv.FormatFloat(float64(size), 'f', 2, 32)
	hdcShadowMu.Lock()
	defer hdcShadowMu.Unlock()
	if sh, ok := hdcShadowImgs[key]; ok {
		return sh
	}
	var sh hdcShadowImg
	if data, err := hdcAssetFS.ReadFile("hdc_assets/" + name); err == nil {
		if img, err := png.Decode(bytes.NewReader(data)); err == nil {
			sh = hdcBlurSilhouette(img, size)
		}
	}
	hdcShadowImgs[key] = sh
	return sh
}

// hdcBlurSilhouette makes img's alpha into the shadow, padded by 3 sigma.
func hdcBlurSilhouette(img image.Image, size float32) hdcShadowImg {
	b := img.Bounds()
	scale := float64(b.Dx()) / float64(size) // image pixels per DIP
	sigma := hdcShadowSigma * scale
	pad := int(math.Ceil(3 * sigma))
	w, h := b.Dx()+2*pad, b.Dy()+2*pad
	a := make([]float64, w*h)
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			_, _, _, al := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			a[(y+pad)*w+x+pad] = float64(al) / 0xffff
		}
	}
	// The Gaussian, separably.
	r := pad
	k := make([]float64, 2*r+1)
	var sum float64
	for i := -r; i <= r; i++ {
		k[i+r] = math.Exp(-float64(i*i) / (2 * sigma * sigma))
		sum += k[i+r]
	}
	for i := range k {
		k[i] /= sum
	}
	tmp := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v float64
			for i := -r; i <= r; i++ {
				if xx := x + i; xx >= 0 && xx < w {
					v += a[y*w+xx] * k[i+r]
				}
			}
			tmp[y*w+x] = v
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.Transparent, image.Point{}, draw.Src)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v float64
			for i := -r; i <= r; i++ {
				if yy := y + i; yy >= 0 && yy < h {
					v += tmp[yy*w+x] * k[i+r]
				}
			}
			out.SetNRGBA(x, y, color.NRGBA{A: uint8(math.Round(math.Min(1, v) * hdcShadowAlpha * 255))})
		}
	}
	return hdcShadowImg{src: ui.NewBitmap(out), pad: float32(float64(pad) / scale)}
}
