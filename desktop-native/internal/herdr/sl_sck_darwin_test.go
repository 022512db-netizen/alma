//go:build darwin

package herdr

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// TestSlSCKConfigCursor: the stream's configuration draws the Mac's
// cursor unless the capture leaves it out for a viewer that draws its own
// pointer. Making a configuration needs no Screen Recording permission.
func TestSlSCKConfigCursor(t *testing.T) {
	if err := slLoadSCK(); err != nil {
		t.Skipf("ScreenCaptureKit unavailable: %v", err)
	}
	for _, hide := range []bool{false, true} {
		c := &slSCKCapture{o: SlCaptureOptions{HideCursor: hide}}
		var shows bool
		slPool(func() {
			cfg := c.config(640, 360, 30)
			shows = objc.Send[bool](cfg, slSCK.sel("showsCursor"))
			cfg.Send(slSCK.sRelease)
		})
		if shows == hide {
			t.Fatalf("HideCursor %v: showsCursor %v", hide, shows)
		}
	}
	var _ SlCursorHider = (*slSCKCapture)(nil)
}

// TestSlSCKCaptures captures the main display for a second through
// ScreenCaptureKit. Without the Screen Recording permission (an ssh session
// on a Mac usually has none) it skips and says so.
func TestSlSCKCaptures(t *testing.T) {
	srcs, err := SlListSources(true, false)
	if err != nil {
		t.Skipf("ScreenCaptureKit unavailable here (Screen Recording permission?): %v", err)
	}
	if len(srcs) == 0 {
		t.Skip("no displays")
	}
	t.Logf("sources: %+v", srcs)
	disp, _, ok := SlParseSource(srcs[0].ID)
	if !ok || disp == 0 || srcs[0].DisplayID == "" || !strings.HasPrefix(srcs[0].ID, "screen:") {
		t.Fatalf("bad source %+v", srcs[0])
	}
	var frames, samples atomic.Int64
	var fw, fh atomic.Int64
	c, err := SlStartCapture(SlCaptureOptions{
		DisplayID: disp, MaxW: 1280, MaxH: 1280, FPS: 30, Audio: true,
		Video: func(f Z4NativeFrame) {
			w, h := f.Size()
			fw.Store(int64(w))
			fh.Store(int64(h))
			if f.(interface{ CVPixelBuffer() uintptr }).CVPixelBuffer() == 0 {
				t.Error("frame without a pixel buffer")
			}
			frames.Add(1)
		},
		PCM: func(pcm []float32) { samples.Add(int64(len(pcm) / 2)) },
	})
	if err != nil {
		t.Skipf("capture refused (Screen Recording permission?): %v", err)
	}
	w, h := c.Size()
	if w > 1280 || h > 1280 || w%2 != 0 || h%2 != 0 {
		t.Fatalf("size %dx%d not fitted to 1280 even", w, h)
	}
	time.Sleep(1500 * time.Millisecond)
	c.Stop()
	t.Logf("%dx%d, %d frames (last %dx%d), audio=%v %d samples", w, h, frames.Load(), fw.Load(), fh.Load(), c.Audio(), samples.Load())
	if frames.Load() == 0 {
		t.Fatal("no frames")
	}
	if int(fw.Load()) != w || int(fh.Load()) != h {
		t.Fatalf("frames %dx%d, capture says %dx%d", fw.Load(), fh.Load(), w, h)
	}
	// The VT encoder takes the pixel buffers as they are.
	n := frames.Load()
	time.Sleep(300 * time.Millisecond)
	if frames.Load() != n {
		t.Fatal("frames after Stop")
	}
}
