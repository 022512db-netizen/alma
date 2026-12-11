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

// fsEnter shows w and takes it to a full-screen Space, or skips where
// AppKit makes none (a locked or headless session).
func fsEnter(t *testing.T, w *window) {
	t.Helper()
	sqOn(func() {
		w.Show()
		w.SetFullScreen(true)
	})
	if !fsWait(func() bool {
		return w.IsFullScreen() && msgRect(w.win, sel("frame")).Size == msgRect(send(w.win, "screen"), sel("frame")).Size
	}) {
		t.Skip("AppKit took no window to a full-screen Space here (a locked or headless session)")
	}
	time.Sleep(time.Second)
	var real bool
	sqOn(func() {
		real = w.IsFullScreen() && msgRect(w.win, sel("frame")).Size == msgRect(send(w.win, "screen"), sel("frame")).Size
	})
	if !real {
		t.Skip("AppKit left the full-screen Space at once here (a locked or headless session)")
	}
}

// Hiding a window in full screen (the close button of an app that keeps
// running, X: ytiihyslqlabpow) takes it out of its Space first: ordered
// out in there, it left the Space behind, black but for the menu bar.
func TestFsHideLeavesFullScreenFirst(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600})
	fsEnter(t, w)
	sqOn(func() {
		w.Hide()
		if w.IsVisible() {
			t.Error("IsVisible right after Hide, want false")
		}
		if !sendBool(w.win, "isVisible") {
			t.Error("ordered out while still in full screen")
		}
	})
	if !fsWait(func() bool { return !w.IsFullScreen() && !sendBool(w.win, "isVisible") }) {
		var fs, vis bool
		sqOn(func() { fs, vis = w.IsFullScreen(), sendBool(w.win, "isVisible") })
		t.Fatalf("full screen %v, on screen %v; want out of full screen and hidden", fs, vis)
	}
	sqOn(func() {
		if w.hideAfterFullScreen {
			t.Error("hide still pending once hidden")
		}
		w.Show()
	})
	time.Sleep(500 * time.Millisecond)
	sqOn(func() {
		if !sendBool(w.win, "isVisible") || w.IsFullScreen() {
			t.Errorf("shown again: on screen %v, full screen %v; want a window on screen", sendBool(w.win, "isVisible"), w.IsFullScreen())
		}
	})
}

// Shown again before it is out of full screen, the window stays.
func TestFsShowCancelsHide(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600})
	fsEnter(t, w)
	sqOn(func() {
		w.Hide()
		w.Show()
	})
	if !fsWait(func() bool { return !w.IsFullScreen() }) {
		t.Fatal("still full screen")
	}
	time.Sleep(time.Second)
	sqOn(func() {
		if !sendBool(w.win, "isVisible") || !w.IsVisible() {
			t.Error("hidden though shown again during the exit")
		}
	})
}

// The hide asked in full screen happens as the window comes out of it,
// and not when it fails to: on a locked screen, where AppKit makes no
// Space, the delegate is called as AppKit calls it.
func TestFsHideOnExitNotification(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600})
	sqOn(func() {
		w.Show()
		w.hideAfterFullScreen = true // Hide in full screen
		if w.IsVisible() {
			t.Error("IsVisible with a hide pending, want false")
		}
		send(w.delegate, "windowDidFailToExitFullScreen:", uintptr(w.win))
		if w.hideAfterFullScreen || !sendBool(w.win, "isVisible") {
			t.Error("a failed exit hid the window, or left the hide pending")
		}
		w.hideAfterFullScreen = true
		send(w.delegate, "windowDidExitFullScreen:", 0)
		if w.hideAfterFullScreen || sendBool(w.win, "isVisible") {
			t.Errorf("after the exit: pending %v, on screen %v; want hidden", w.hideAfterFullScreen, sendBool(w.win, "isVisible"))
		}
		w.Show()
		if !sendBool(w.win, "isVisible") {
			t.Error("not shown again")
		}
	})
}
