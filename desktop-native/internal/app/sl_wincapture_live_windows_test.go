//go:build windows

package app

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// TestSlwCaptureLive runs the display capture for a few seconds in a
// signed-in session (a scheduled task with /IT, as TestSlwLive), asking
// for a new picture every tick, and says how many it handed a second.
func TestSlwCaptureLive(t *testing.T) {
	if os.Getenv("ALMA_SLW_LIVE") == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	srcs, err := slwListSources(true, false)
	if err != nil || len(srcs) == 0 {
		t.Fatalf("sources: %v %v", srcs, err)
	}
	t.Logf("sources: %+v, main %d", srcs, slwMainDisplay())
	for _, box := range []int{1920, 1280} {
		var n, lit atomic.Int32
		var size atomic.Value
		sc, err := slwStartCapture(herdr.SlCaptureOptions{
			MaxW: box, MaxH: box, FPS: 30,
			Video: func(f herdr.Z4NativeFrame) {
				w, h := f.Size()
				size.Store([2]int{w, h})
				n.Add(1)
				if rf, ok := f.(*herdr.Z4RGBAFrame); ok {
					for _, b := range rf.Img.Pix[:min(len(rf.Img.Pix), 1<<20)] {
						if b != 0 && b != 255 {
							lit.Add(1)
							break
						}
					}
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		c := sc.(*slwCapture)
		end := time.Now().Add(3 * time.Second)
		for time.Now().Before(end) {
			_ = c.Refresh()
			time.Sleep(5 * time.Millisecond)
		}
		c.Stop()
		w, h := c.Size()
		t.Logf("box %d: %d×%d, %.1f pictures/s (%d lit), last %v", box, w, h, float64(n.Load())/3, lit.Load(), size.Load())
		if n.Load() < 30 {
			t.Errorf("box %d: only %d pictures in 3s", box, n.Load())
		}
		if lit.Load() == 0 {
			t.Errorf("box %d: every picture blank", box)
		}
	}
}

// TestSlwGrabberCost times one tick's work (blit, compare, BGRA→RGBA)
// without the desktop check, so it runs in ssh's session too (its picture
// is black there, the cost the same).
func TestSlwGrabberCost(t *testing.T) {
	if os.Getenv("ALMA_SLW_LIVE") == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	mon, err := slwMonitor(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sz := range [][2]int{{1920, 1080}, {1280, 720}} {
		var g slwGrabber
		if err := g.ensure(int(mon.Right-mon.Left), int(mon.Bottom-mon.Top)); err != nil {
			t.Fatal(err)
		}
		var prev []byte
		img := make([]byte, sz[0]*sz[1]*4)
		const n = 60
		start := time.Now()
		for i := 0; i < n; i++ {
			px, ok := g.grab(mon, sz[0], sz[1], true)
			if !ok {
				t.Fatalf("%v: grab failed", sz)
			}
			_ = slwSame(prev, px)
			prev = append(prev[:0], px...)
			slwToRGBA(img, px)
		}
		per := time.Since(start) / n
		g.free()
		t.Logf("%d×%d from %d×%d: %v a tick (%.0f/s max)", sz[0], sz[1], mon.Right-mon.Left, mon.Bottom-mon.Top, per, float64(time.Second)/float64(per))
	}
}
