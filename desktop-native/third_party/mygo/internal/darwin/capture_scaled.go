//go:build darwin

package darwin

import "github.com/ebitengine/purego/objc"

// CapturePageScaled renders the snapshot scale image pixels per CSS pixel:
// WKSnapshotConfiguration.snapshotWidth (in points) has WebKit paint the
// page afresh at that size instead of copying what the screen shows.
func (w *window) CapturePageScaled(scale float64, cb func([]byte, error)) {
	withPool(func() {
		backing := 1.0
		if win := send(w.web, "window"); win != 0 {
			if f := msgFloat(win, sel("backingScaleFactor")); f > 0 {
				backing = f
			}
		}
		width := msgRect(w.web, sel("bounds")).Size.Width
		conf := autorelease(send(send(class("WKSnapshotConfiguration"), "alloc"), "init"))
		send(conf, "setSnapshotWidth:", uintptr(msgFloatID(class("NSNumber"), sel("numberWithDouble:"), width*scale/backing)))
		blk := newBlock(func(_ objc.Block, img id, err id) {
			if err != 0 || img == 0 {
				cb(nil, nsError(err))
				return
			}
			withPool(func() { cb(pngFromImage(img), nil) })
		})
		defer blk.Release()
		send(w.web, "takeSnapshotWithConfiguration:completionHandler:", uintptr(conf), uintptr(blk))
	})
}
