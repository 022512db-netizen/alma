//go:build darwin

package herdr

// The privacy screen (app/sl_privacy_darwin.go) is a black window over
// every display; the phone must see the desktop beneath it, never the
// black. Every display capture made here leaves its windows out
// (SCContentFilter initWithDisplay:excludingWindows:), streams already
// running included (updateContentFilter), and SlProbeDisplay reads a
// patch of a display through that same filter, so the curtain is drawn
// only once the capture is seen to leave it out.

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

// slExcl is the windows every display capture leaves out. mu is held
// while it changes and while a capture starts (slStartSCK).
var slExcl struct {
	mu  sync.Mutex
	ids []uint32
}

// slDisplayFilter is a new (+1) filter for display d without the windows
// ids that content lists; missing counts those it does not list (closed,
// or too new for it). Inside slPool.
func slDisplayFilter(content, d objc.ID, ids []uint32) (filter objc.ID, missing int) {
	sel := slSCK.sel
	arr := objc.ID(objc.GetClass("NSMutableArray")).Send(sel("array"))
	found := 0
	if len(ids) > 0 {
		for _, w := range slArray(content.Send(sel("windows"))) {
			id := objc.Send[uint32](w, sel("windowID"))
			for _, x := range ids {
				if x == id {
					arr.Send(sel("addObject:"), w)
					found++
					break
				}
			}
		}
	}
	filter = objc.ID(objc.GetClass("SCContentFilter")).Send(slSCK.sAlloc).Send(sel("initWithDisplay:excludingWindows:"), d, arr)
	return filter, len(ids) - found
}

// SlExcludeWindows makes every display capture leave out the windows ids
// (CGWindowIDs, on screen), running ones at once; nil brings them all
// back. An error means some capture may still show them.
func SlExcludeWindows(ids []uint32) error {
	slExcl.mu.Lock()
	defer slExcl.mu.Unlock()
	if len(ids) == 0 {
		// Always clear stored exclusions first so a locked screen (where SCK
		// lists no displays) cannot leave stale window ids behind.
		slExcl.ids = nil
	}
	if err := slLoadSCK(); err != nil {
		return err
	}
	var content objc.ID
	// A window just ordered in can take a moment to be listed.
	for try := 0; ; try++ {
		c, err := slShareable()
		if err != nil {
			return err
		}
		missing := 0
		slPool(func() {
			d := objc.ID(0)
			if ds := slArray(c.Send(slSCK.sel("displays"))); len(ds) > 0 {
				d = ds[0]
			}
			if d == 0 {
				missing = -1
				return
			}
			f, n := slDisplayFilter(c, d, ids)
			f.Send(slSCK.sRelease)
			missing = n
		})
		if missing == 0 {
			content = c
			break
		}
		c.Send(slSCK.sRelease)
		if missing < 0 {
			return errors.New("ScreenCaptureKit lists no display")
		}
		if try >= 20 {
			return fmt.Errorf("ScreenCaptureKit does not list %d of the windows %v", missing, ids)
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer content.Send(slSCK.sRelease)
	slExcl.ids = append([]uint32(nil), ids...)
	var errs []error
	slSCK.live.Range(func(_, v any) bool {
		c := v.(*slSCKCapture)
		if c.o.DisplayID == 0 || c.stopped.Load() {
			return true
		}
		if err := c.setFilter(content); err != nil {
			errs = append(errs, fmt.Errorf("display %d: %w", c.o.DisplayID, err))
		}
		return true
	})
	return errors.Join(errs...)
}

// setFilter hands the running display capture a filter without
// slExcl.ids (slExcl.mu held).
func (c *slSCKCapture) setFilter(content objc.ID) error {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	if c.stopped.Load() || c.stream == 0 {
		return nil
	}
	var filter objc.ID
	slPool(func() {
		for _, d := range slArray(content.Send(slSCK.sel("displays"))) {
			if objc.Send[uint32](d, slSCK.sel("displayID")) == c.o.DisplayID {
				filter, _ = slDisplayFilter(content, d, slExcl.ids)
				break
			}
		}
	})
	if filter == 0 {
		return ErrSlSourceGone
	}
	defer slPool(func() { filter.Send(slSCK.sRelease) })
	if !slResponds(c.stream, "updateContentFilter:completionHandler:") {
		return errors.New("ScreenCaptureKit cannot change a running stream's filter")
	}
	ch := make(chan error, 1)
	block := objc.NewBlock(func(_ objc.Block, nserr objc.ID) { ch <- slNSError(nserr) })
	defer block.Release()
	slPool(func() { c.stream.Send(slSCK.sel("updateContentFilter:completionHandler:"), filter, block) })
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		return errors.New("ScreenCaptureKit: updateContentFilter timed out")
	}
}

// SlProbeDisplay reads x, y, w, h (points from the display's top-left)
// of the display as its captures see it, scaled to outW×outH BGRA in
// sRGB (rows outW*4 bytes).
func SlProbeDisplay(displayID uint32, x, y, w, h float64, outW, outH int) ([]byte, error) {
	if w <= 0 || h <= 0 || outW < 1 || outH < 1 {
		return nil, errors.New("nothing to read")
	}
	got := make(chan []byte, 1)
	o := SlCaptureOptions{
		DisplayID: displayID, MaxW: outW, MaxH: outH, FPS: 30,
		HideCursor: true, Full: true,
		probe: [4]float64{x, y, w, h},
	}
	o.Video = func(f Z4NativeFrame) {
		sf, ok := f.(*slFrame)
		if !ok {
			return
		}
		if px := sf.bgra(outW, outH); px != nil {
			select {
			case got <- px:
			default:
			}
		}
	}
	c, err := slStartSCK(o)
	if err != nil {
		return nil, err
	}
	defer c.Stop()
	select {
	case px := <-got:
		return px, nil
	case <-time.After(3 * time.Second):
		return nil, errors.New("ScreenCaptureKit: no picture to check")
	}
}

// bgra copies a BGRA frame of at least w×h, nil for any other.
func (f *slFrame) bgra(w, h int) []byte {
	s := &slSCK
	if s.pbLock == nil || f.w < w || f.h < h {
		return nil
	}
	const readOnly = 1
	if s.pbLock(f.pb, readOnly) != 0 {
		return nil
	}
	defer s.pbUnlock(f.pb, readOnly)
	if s.pbFormat(f.pb) != slPixBGRA {
		return nil
	}
	base, row := s.pbBase(f.pb), s.pbRow(f.pb)
	if base == 0 || row < uintptr(w*4) {
		return nil
	}
	out := make([]byte, w*h*4)
	for j := range h {
		copy(out[j*w*4:(j+1)*w*4], unsafe.Slice((*byte)(rtcCPtr(base+uintptr(j)*row)), w*4))
	}
	return out
}

// SlFramePixels copies a BGRA frame (SlCaptureOptions.Full) as tight
// rows; nil for any other.
func SlFramePixels(f Z4NativeFrame) (px []byte, w, h int) {
	sf, ok := f.(*slFrame)
	if !ok {
		return nil, 0, 0
	}
	if px = sf.bgra(sf.w, sf.h); px == nil {
		return nil, 0, 0
	}
	return px, sf.w, sf.h
}
