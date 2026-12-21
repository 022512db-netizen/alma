//go:build linux

package app

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// TestSlx11CaptureLive runs the X11 capture against $DISPLAY (skipped
// without one): pictures come at the frame rate asked for, not the
// screenshot pump's.
func TestSlx11CaptureLive(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X display")
	}
	var frames atomic.Int32
	var size atomic.Value
	c, err := slx11StartCapture(herdr.SlCaptureOptions{
		MaxW: 1920, MaxH: 1080, FPS: 60,
		Video: func(f herdr.Z4NativeFrame) {
			w, h := f.Size()
			size.Store([2]int{w, h})
			frames.Add(1)
		},
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Stop()
	r := c.(herdr.SlRefresher)
	start := time.Now()
	n0 := frames.Load()
	// A still screen hands no new frames; Refresh forces one each time.
	for time.Since(start) < 2*time.Second {
		_ = r.Refresh()
		time.Sleep(5 * time.Millisecond)
	}
	got := float64(frames.Load()-n0) / time.Since(start).Seconds()
	slx.mu.Lock()
	shm := !slxSegNewFailedForTest()
	slx.mu.Unlock()
	w, h := c.Size()
	t.Logf("X11 capture: %.1f fps at %v (sent %v), shm=%v", got, [2]int{w, h}, size.Load(), shm)
	if got < 20 {
		t.Fatalf("only %.1f fps", got)
	}
}

func slxSegNewFailedForTest() bool {
	s := slxSegNew(16, 16)
	if s == nil {
		return true
	}
	s.free()
	return false
}
