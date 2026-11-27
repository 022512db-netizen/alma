//go:build darwin && sqreal

package darwin

// Real AppKit tests of full screen (X: stlomib): a window created full
// screen goes there once it shows, not while AppKit has not ordered it in,
// and comes out of it resizable, in its normal frame, inside the visible
// frame of its screen.
//
//	go test -tags sqreal -count=1 -run Fs -v ./internal/darwin

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

type fsH struct{ sqH }

func (fsH) Maximized()   {}
func (fsH) Unmaximized() {}

func fsNew(t *testing.T, o platform.WindowOptions) *window {
	t.Helper()
	var w *window
	sqOn(func() {
		loadSurface()
		b := New()
		theBackend = b
		o.TitleBarStyle, o.Resizable, o.Closable, o.Minimizable, o.Maximizable, o.Fullscreenable, o.Movable, o.HasShadow = "hidden", true, true, true, true, true, true, true
		pw, err := b.NewWindow(&o, fsH{})
		if err != nil {
			t.Fatal(err)
		}
		w = pw.(*window)
	})
	t.Cleanup(func() {
		sqOn(func() {
			if w.IsFullScreen() {
				w.SetFullScreen(false)
			}
		})
		time.Sleep(time.Second)
		sqOn(func() { w.Close() })
	})
	return w
}

func fsWait(cond func() bool) bool {
	for range 50 {
		var ok bool
		sqOn(func() { ok = cond() })
		if ok {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestFsPendingUntilShown(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600, FullScreen: true})
	sqOn(func() {
		if !w.pendingFullScreen || w.IsFullScreen() {
			t.Errorf("created hidden: pending %v, full screen %v; want pending only", w.pendingFullScreen, w.IsFullScreen())
		}
		w.SetFullScreen(false)
		if w.pendingFullScreen {
			t.Error("SetFullScreen(false) left full screen pending")
		}
		w.SetFullScreen(true)
		w.Show()
		if w.pendingFullScreen {
			t.Error("still pending once shown")
		}
	})
}

func TestFsLeavesResizableInVisibleFrame(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600})
	var before NSRect
	sqOn(func() {
		w.Show()
		before = msgRect(w.win, sel("frame"))
		w.SetFullScreen(true)
	})
	// On a locked screen AppKit may set the full-screen style with no
	// Space, the frame unchanged: that proves nothing here.
	if !fsWait(func() bool {
		return w.IsFullScreen() && msgRect(w.win, sel("frame")).Size == msgRect(send(w.win, "screen"), sel("frame")).Size
	}) {
		t.Skip("AppKit took no window to a full-screen Space here (a locked or headless session)")
	}
	time.Sleep(time.Second)
	var real bool
	sqOn(func() {
		f, sf := msgRect(w.win, sel("frame")), msgRect(send(w.win, "screen"), sel("frame"))
		t.Logf("full screen %v: frame %v, screen %v", w.IsFullScreen(), f, sf)
		real = w.IsFullScreen() && f.Size == sf.Size
	})
	if !real {
		t.Skip("AppKit left the full-screen Space at once here (a locked or headless session)")
	}
	sqOn(func() { w.SetFullScreen(false) })
	if !fsWait(func() bool { return !w.IsFullScreen() }) {
		t.Fatal("still full screen")
	}
	time.Sleep(time.Second)
	sqOn(func() {
		f := msgRect(w.win, sel("frame"))
		vf := msgRect(send(w.win, "screen"), sel("visibleFrame"))
		t.Logf("left: frame %v, visible frame %v, resizable %v", f, vf, w.IsResizable())
		if !w.IsResizable() {
			t.Error("not resizable after leaving full screen")
		}
		if f != before {
			t.Errorf("frame %v after leaving full screen, want %v", f, before)
		}
		if f.Origin.Y+f.Size.Height > vf.Origin.Y+vf.Size.Height || f.Origin.Y < vf.Origin.Y {
			t.Errorf("frame %v out of the visible frame %v", f, vf)
		}
	})
}
