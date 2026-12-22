//go:build linux && (amd64 || arm64)

package linux

import (
	"errors"
	"image"
	"unsafe"
)

// cairo_format_t of the image surfaces a WebKitGTK snapshot comes as.
const (
	cairoFormatARGB32 = 0
	cairoFormatRGB24  = 1
)

var errRawSnapshot = errors.New("mygo: the snapshot is not an image surface")

// CapturePageRaw is CapturePage as pixels (platform.RawCapturer); scale is
// not used, as CapturePageScaled isn't here. Only the copy of the
// snapshot's pixels runs on the main thread: CapturePage's PNG, encoded by
// cairo on the main thread, took long enough that a page mirrored a few
// times a second (the PiP panel's 220ms frames) stalled every window of the
// app, the mirror with them (Discord: tangcuyu). cb is called on another
// goroutine once the pixels are turned to RGBA.
func (w *window) CapturePageRaw(_ float64, cb func(*image.RGBA, error)) {
	id := pending.add(func(source, res ptr) {
		var gerr ptr
		surface := webkitWebViewGetSnapshotFinish(source, res, &gerr)
		if gerr != 0 {
			cb(nil, gErr(gerr))
			return
		}
		buf, wd, ht, stride, opaque, ok := copySurface(surface)
		cairoSurfaceDestroy(surface)
		if !ok {
			cb(nil, errRawSnapshot)
			return
		}
		go func() { cb(cairoToRGBA(buf, wd, ht, stride, opaque), nil) }()
	})
	webkitWebViewGetSnapshot(w.web, 0, 0, 0, cbAsyncReady, id)
}

// copySurface copies an ARGB32 or RGB24 image surface's rows out.
func copySurface(surface ptr) (buf []byte, wd, ht, stride int, opaque, ok bool) {
	if surface == 0 {
		return nil, 0, 0, 0, false, false
	}
	cairoSurfaceFlush(surface)
	format := cairoImageSurfaceGetFormat(surface)
	if format != cairoFormatARGB32 && format != cairoFormatRGB24 {
		return nil, 0, 0, 0, false, false
	}
	wd, ht = int(cairoImageSurfaceGetWidth(surface)), int(cairoImageSurfaceGetHeight(surface))
	stride = int(cairoImageSurfaceGetStride(surface))
	data := cairoImageSurfaceGetData(surface)
	if data == nil || wd <= 0 || ht <= 0 || stride < wd*4 {
		return nil, 0, 0, 0, false, false
	}
	return append([]byte(nil), unsafe.Slice((*byte)(data), stride*ht)...), wd, ht, stride, format == cairoFormatRGB24, true
}

// cairoToRGBA turns cairo's native-endian premultiplied ARGB (B, G, R, A
// in memory on the little-endian machines Linux runs on) into RGBA, which
// is premultiplied too; RGB24's unused byte becomes opaque.
func cairoToRGBA(buf []byte, wd, ht, stride int, opaque bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	for y := 0; y < ht; y++ {
		src := buf[y*stride : y*stride+wd*4]
		dst := img.Pix[y*img.Stride : y*img.Stride+wd*4]
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
			if opaque {
				dst[i+3] = 0xff
			}
		}
	}
	return img
}
