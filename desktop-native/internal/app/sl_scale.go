package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// slScaleBGRA scales a sw×sh picture of 4-byte pixels (src, tightly packed)
// down to dw×dh (dst): each pixel the average of the source pixels its
// area covers, so text stays legible as with GDI's HALFTONE, a band of rows
// per core. The fourth byte is averaged like the others.
func slScaleBGRA(dst []byte, dw, dh int, src []byte, sw, sh int) {
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return
	}
	xs := make([]int32, dw+1)
	for x := 0; x <= dw; x++ {
		xs[x] = int32(x * sw / dw)
	}
	herdr.Z4Bands(dw, dh, func(r0, r1 int) {
		for y := r0; y < r1; y++ {
			y0, y1 := y*sh/dh, (y+1)*sh/dh
			if y1 <= y0 {
				y1 = y0 + 1
			}
			out := dst[y*dw*4:]
			for x := 0; x < dw; x++ {
				x0, x1 := int(xs[x]), int(xs[x+1])
				if x1 <= x0 {
					x1 = x0 + 1
				}
				var s0, s1, s2, s3 uint32
				for sy := y0; sy < y1; sy++ {
					row := src[(sy*sw+x0)*4 : (sy*sw+x1)*4]
					for i := 0; i < len(row); i += 4 {
						s0 += uint32(row[i])
						s1 += uint32(row[i+1])
						s2 += uint32(row[i+2])
						s3 += uint32(row[i+3])
					}
				}
				n := uint32((x1 - x0) * (y1 - y0))
				h := n / 2
				o := out[4*x : 4*x+4]
				o[0], o[1], o[2], o[3] = byte((s0+h)/n), byte((s1+h)/n), byte((s2+h)/n), byte((s3+h)/n)
			}
		}
	})
}
