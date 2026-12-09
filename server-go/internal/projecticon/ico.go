package projecticon

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
)

func fmtSscan(s string, f *float64) (int, error) { return fmt.Sscan(s, f) }

// icoBitmap is the largest of an .ico's bitmap (DIB) entries, the ones
// icoPNG leaves to the decoder: 32-bit with alpha, or 24/8/4/1-bit with
// the AND mask for transparency.
func icoBitmap(b []byte) (image.Image, bool) {
	n := int(binary.LittleEndian.Uint16(b[4:]))
	var best []byte
	bestW := 0
	for i := 0; i < n && 6+16*(i+1) <= len(b); i++ {
		e := 6 + 16*i
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		size := int(binary.LittleEndian.Uint32(b[e+8:]))
		off := int(binary.LittleEndian.Uint32(b[e+12:]))
		if off < 0 || size < 40 || off+size > len(b) {
			continue
		}
		if w > bestW {
			best, bestW = b[off:off+size], w
		}
	}
	if best == nil {
		return nil, false
	}
	return dib(best)
}

// dib decodes an icon's BITMAPINFOHEADER bitmap: its height counts the
// colour rows and the mask rows, bottom up.
func dib(d []byte) (image.Image, bool) {
	hdr := int(binary.LittleEndian.Uint32(d[0:]))
	if hdr < 40 || hdr > len(d) {
		return nil, false
	}
	w := int(int32(binary.LittleEndian.Uint32(d[4:])))
	h := int(int32(binary.LittleEndian.Uint32(d[8:]))) / 2
	bpp := int(binary.LittleEndian.Uint16(d[14:]))
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 || binary.LittleEndian.Uint32(d[16:]) != 0 {
		return nil, false
	}
	var palette []color.NRGBA
	at := hdr
	if bpp <= 8 {
		colors := int(binary.LittleEndian.Uint32(d[32:]))
		if colors == 0 {
			colors = 1 << bpp
		}
		if at+4*colors > len(d) {
			return nil, false
		}
		for i := range colors {
			p := d[at+4*i:]
			palette = append(palette, color.NRGBA{p[2], p[1], p[0], 255})
		}
		at += 4 * colors
	} else if bpp != 24 && bpp != 32 {
		return nil, false
	}
	stride := (w*bpp + 31) / 32 * 4
	maskStride := (w + 31) / 32 * 4
	if at+stride*h > len(d) {
		return nil, false
	}
	mask := at + stride*h
	hasMask := bpp != 32 && mask+maskStride*h <= len(d)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := range h {
		row := d[at+(h-1-y)*stride:]
		for x := range w {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{row[4*x+2], row[4*x+1], row[4*x], row[4*x+3]}
				anyAlpha = anyAlpha || c.A != 0
			case 24:
				c = color.NRGBA{row[3*x+2], row[3*x+1], row[3*x], 255}
			default:
				bit := x * bpp
				v := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if v < len(palette) {
					c = palette[v]
				}
			}
			if hasMask {
				m := d[mask+(h-1-y)*maskStride:]
				if m[x/8]>>(7-x%8)&1 == 1 {
					c.A = 0
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// A 32-bit bitmap with every alpha 0 is drawn opaque.
	if bpp == 32 && !anyAlpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	return img, true
}
