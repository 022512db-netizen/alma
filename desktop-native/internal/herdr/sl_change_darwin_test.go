//go:build darwin

package herdr

import (
	"testing"
	"unsafe"
)

// TestSlFrameChangedSince reads the share that changed straight off the
// capture's pixel buffers (the luma plane, as ScreenCaptureKit hands
// them): a caret-sized change is a small one, a quarter of the screen is
// not, and the same picture again is no change at all.
func TestSlFrameChangedSince(t *testing.T) {
	const w, h = 1920, 1080
	paint := func(f *slFrame, x0, y0, x1, y1 int, v byte) {
		s := &slSCK
		if s.pbLock(f.pb, 0) != 0 {
			t.Fatal("lock")
		}
		base, row := s.pbPlaneBase(f.pb, 0), int(s.pbPlaneRow(f.pb, 0))
		yp := unsafe.Slice((*byte)(rtcCPtr(base)), row*h)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				yp[y*row+x] = v
			}
		}
		s.pbUnlock(f.pb, 0)
	}
	var g slGrid
	a := slTestPixbuf(t, w, h, 120, 128, 128)
	defer a.Release()
	if v := a.changedSince(&g); v != 1 {
		t.Fatalf("first picture: %v", v)
	}
	if v := a.changedSince(&g); v != 0 {
		t.Fatalf("same picture: %v", v)
	}
	b := slTestPixbuf(t, w, h, 120, 128, 128)
	defer b.Release()
	paint(b, 500, 300, 512, 324, 16) // a caret
	if v := b.changedSince(&g); v <= 0 || v >= z4SmallChange {
		t.Fatalf("caret: %v", v)
	}
	c := slTestPixbuf(t, w, h, 120, 128, 128)
	defer c.Release()
	paint(c, 0, 0, w/2, h/2, 200) // a window dragged over a quarter
	if v := c.changedSince(&g); v < 0.24 || v > 0.26 {
		t.Fatalf("quarter: %v", v)
	}
	// The frame says it to the sender.
	if z4SmallFrame(c) {
		t.Fatal("a frame that wasn't measured taken as small")
	}
	c.changed, c.changedOK = 0.002, true
	if !z4SmallFrame(c) {
		t.Fatal("the sender doesn't read the frame's share")
	}
	c.changed, c.changedOK = c.changedSince(&g), true
	if !z4SmallFrame(c) {
		t.Fatal("the same picture again (no change) not taken as small")
	}
}
