package herdr

import (
	"image"
	"unsafe"
)

// rtcYUV420 is a decoded 4:2:0 picture: a luma plane and two chroma
// planes, which may be one interleaved plane (NV12: v = u[1:], step 2).
type rtcYUV420 struct {
	y, u, v           []byte
	yStride, uvStride int
	uvStep            int
	w, h              int
	full              bool // full-range (JPEG) levels rather than 16–235
}

// rtcYUVToRGBA converts p into dst (p.w×p.h, opaque), BT.601.
func rtcYUVToRGBA(dst *image.RGBA, p *rtcYUV420) {
	for row := 0; row < p.h; row++ {
		ys := p.y[row*p.yStride:]
		cs := (row >> 1) * p.uvStride
		us, vs := p.u[cs:], p.v[cs:]
		o := dst.Pix[row*dst.Stride : row*dst.Stride+4*p.w]
		for x := 0; x < p.w; x++ {
			c := (x >> 1) * p.uvStep
			yy, d, e := int32(ys[x]), int32(us[c])-128, int32(vs[c])-128
			var r, g, b int32
			if p.full {
				yy <<= 8
				r = (yy + 359*e + 128) >> 8
				g = (yy - 88*d - 183*e + 128) >> 8
				b = (yy + 454*d + 128) >> 8
			} else {
				yy = 298 * (yy - 16)
				r = (yy + 409*e + 128) >> 8
				g = (yy - 100*d - 208*e + 128) >> 8
				b = (yy + 516*d + 128) >> 8
			}
			o[4*x] = rtcClamp8(r)
			o[4*x+1] = rtcClamp8(g)
			o[4*x+2] = rtcClamp8(b)
			o[4*x+3] = 0xff
		}
	}
}

func rtcClamp8(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// rtcCPtr is an address in C memory as a pointer (outside Go's heap, so
// the GC ignores it).
func rtcCPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }
