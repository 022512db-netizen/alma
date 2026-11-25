package app

// The phone's view of a Linux X11 computer: the server runs as this app's
// sidecar, with the electron shim's desktopCapturer, which makes no
// pictures, so screen-linux.ts asks this app (in the user's X session) for
// the display through the capture host's POST /screen/shot, as on Windows
// (sl_winscreen.go). The grab is the root window's pixels (XGetImage, with
// the pointer from XFixes drawn in when asked), sl_x11screen_linux.go; the
// input stays xdotool's, in screen-linux.ts. What is here is the part that
// is plain arithmetic, tested on every platform.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"

	"golang.org/x/image/draw"

	"github.com/egoist/mygo"
)

// slxRect is a region of the root window in X's (device) pixels.
type slxRect struct{ X, Y, W, H int }

// slxRegion is the display id names (mygo's, as the power feed reports
// them to the shim) in device pixels, clipped to the root window of
// rootW×rootH, so XGetImage never asks for pixels outside it (a BadMatch).
// No id, an id that is gone, or no displays at all: the primary display,
// else the whole root.
func slxRegion(ds []mygo.Display, id *int64, rootW, rootH int) (slxRect, error) {
	if rootW <= 0 || rootH <= 0 {
		return slxRect{}, errors.New("no screen to capture")
	}
	var d *mygo.Display
	for i := range ds {
		if id != nil && ds[i].ID == *id {
			d = &ds[i]
			break
		}
	}
	if d == nil {
		for i := range ds {
			if ds[i].Primary {
				d = &ds[i]
				break
			}
		}
	}
	if d == nil && len(ds) > 0 {
		d = &ds[0]
	}
	r := slxRect{0, 0, rootW, rootH}
	if d != nil && d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		s := d.ScaleFactor
		if s <= 0 {
			s = 1
		}
		px := func(v int) int { return int(math.Round(float64(v) * s)) }
		r = slxRect{px(d.Bounds.X), px(d.Bounds.Y), px(d.Bounds.Width), px(d.Bounds.Height)}
	}
	x0, y0 := max(0, r.X), max(0, r.Y)
	x1, y1 := min(rootW, r.X+r.W), min(rootH, r.Y+r.H)
	if x1 <= x0 || y1 <= y0 {
		return slxRect{}, fmt.Errorf("the display (%d,%d %d×%d) is outside the screen (%d×%d)", r.X, r.Y, r.W, r.H, rootW, rootH)
	}
	return slxRect{x0, y0, x1 - x0, y1 - y0}, nil
}

// slxFormat is how an XImage's ZPixmap data is laid out.
type slxFormat struct {
	Width, Height int
	BytesPerLine  int
	BitsPerPixel  int
	// MSBFirst: the pixel's bytes are big-endian (byte_order MSBFirst).
	MSBFirst         bool
	Red, Green, Blue uint32 // the channels' masks
}

// slxChannel is the 8-bit value of the bits mask selects in p.
func slxChannel(p, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	shift := 0
	for mask&1 == 0 {
		mask >>= 1
		shift++
	}
	v := (p >> shift) & mask
	if mask == 0xff {
		return uint8(v)
	}
	return uint8((uint64(v)*255 + uint64(mask)/2) / uint64(mask))
}

// slxToRGBA is an XImage's true-colour pixels as an opaque RGBA picture.
func slxToRGBA(data []byte, f slxFormat) (*image.RGBA, error) {
	bpp := f.BitsPerPixel / 8
	if f.BitsPerPixel%8 != 0 || bpp < 2 || bpp > 4 {
		return nil, fmt.Errorf("the screen's pixels are %d bits each, which Alma can't read", f.BitsPerPixel)
	}
	if f.Width <= 0 || f.Height <= 0 || f.BytesPerLine < f.Width*bpp || len(data) < (f.Height-1)*f.BytesPerLine+f.Width*bpp {
		return nil, errors.New("the screen's picture came back short")
	}
	img := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	fast := bpp == 4 && !f.MSBFirst && f.Red == 0xff0000 && f.Green == 0xff00 && f.Blue == 0xff
	for y := 0; y < f.Height; y++ {
		src := data[y*f.BytesPerLine : y*f.BytesPerLine+f.Width*bpp]
		dst := img.Pix[y*img.Stride : y*img.Stride+f.Width*4]
		if fast { // BGRx, what nearly every X server has
			for i := 0; i < len(src); i += 4 {
				dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
			}
			continue
		}
		for x := 0; x < f.Width; x++ {
			var p uint32
			b := src[x*bpp : x*bpp+bpp]
			for i := range bpp {
				if f.MSBFirst {
					p = p<<8 | uint32(b[i])
				} else {
					p |= uint32(b[i]) << (8 * i)
				}
			}
			o := x * 4
			dst[o], dst[o+1], dst[o+2], dst[o+3] = slxChannel(p, f.Red), slxChannel(p, f.Green), slxChannel(p, f.Blue), 255
		}
	}
	return img, nil
}

// slxCursor is the pointer as XFixes gives it: premultiplied ARGB pixels,
// and where its top-left corner is on the root window.
type slxCursor struct {
	X, Y, W, H int
	Pixels     []uint32
}

// slxDrawCursor draws c into img, which shows region scaled by scale.
func slxDrawCursor(img *image.RGBA, c slxCursor, region slxRect, scale float64) {
	if c.W <= 0 || c.H <= 0 || len(c.Pixels) < c.W*c.H || scale <= 0 {
		return
	}
	ox := float64(c.X-region.X) * scale
	oy := float64(c.Y-region.Y) * scale
	b := img.Bounds()
	x0, y0 := max(b.Min.X, int(math.Floor(ox))), max(b.Min.Y, int(math.Floor(oy)))
	x1, y1 := min(b.Max.X, int(math.Ceil(ox+float64(c.W)*scale))), min(b.Max.Y, int(math.Ceil(oy+float64(c.H)*scale)))
	for y := y0; y < y1; y++ {
		sy := int((float64(y) + 0.5 - oy) / scale)
		if sy < 0 || sy >= c.H {
			continue
		}
		for x := x0; x < x1; x++ {
			sx := int((float64(x) + 0.5 - ox) / scale)
			if sx < 0 || sx >= c.W {
				continue
			}
			p := c.Pixels[sy*c.W+sx]
			a := p >> 24
			if a == 0 {
				continue
			}
			o := img.PixOffset(x, y)
			for i, sh := range [3]uint{16, 8, 0} {
				s := (p >> sh) & 0xff
				d := uint32(img.Pix[o+i])
				img.Pix[o+i] = uint8(min(255, s+(d*(255-a)+127)/255))
			}
		}
	}
}

// slxEncode scales img down to maxW (0: as it is) and encodes it at
// quality 0…1, as slwShot's pictures.
func slxEncode(img *image.RGBA, maxW int, quality float64) ([]byte, int, int, error) {
	w, h := slwFit(img.Bounds().Dx(), img.Bounds().Dy(), maxW)
	if w == 0 {
		return nil, 0, 0, errors.New("no display to capture")
	}
	out := img
	if w != img.Bounds().Dx() {
		out = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(out, out.Bounds(), img, img.Bounds(), draw.Src, nil)
	}
	q := int(quality*100 + 0.5)
	if q < 1 || q > 100 {
		q = 55
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: q}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}
