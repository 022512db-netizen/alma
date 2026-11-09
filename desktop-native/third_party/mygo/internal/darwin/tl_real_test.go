//go:build darwin && sqreal

package darwin

// Real AppKit test of SetTrafficLightFrames: the traffic lights stay nearly
// transparent on their frames over the window's drawn ones through the
// changes that lay the title bar out again or make the buttons anew. A
// retro theme's round trip (SetSquareCorners) made AppKit's buttons anew,
// opaque, and two sets of traffic lights showed (Discord).
//
//	go test -tags sqreal -count=1 -run Tl -v ./internal/darwin

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

func TestTlFramesStayTransparent(t *testing.T) {
	var w *window
	sqOn(func() {
		loadSurface()
		b := New()
		theBackend = b
		pw, err := b.NewWindow(&platform.WindowOptions{
			Width: 420, Height: 300, TitleBarStyle: "hidden", CornerRadius: 12,
			Resizable: true, Closable: true, Minimizable: true, HasShadow: true,
			TrafficLightPosition: &platform.Point{X: 19, Y: 21},
		}, sqH{})
		if err != nil {
			t.Fatal(err)
		}
		w = pw.(*window)
		pw.Show()
		send(w.win, "makeKeyAndOrderFront:", 0)
	})
	t.Cleanup(func() { sqOn(func() { w.Close() }) })
	time.Sleep(500 * time.Millisecond)
	frames := []platform.Frame{
		{X: 16.25, Y: 18.875, Width: 9.75, Height: 9.75},
		{X: 32.5, Y: 18.875, Width: 9.75, Height: 9.75},
		{X: 48.75, Y: 18.875, Width: 9.75, Height: 9.75},
	}
	sqOn(func() { w.SetTrafficLightFrames(frames) })
	time.Sleep(200 * time.Millisecond)
	check := func(label string) {
		t.Helper()
		sqOn(func() {
			for i := uintptr(0); i < 3; i++ {
				b := send(w.win, "standardWindowButton:", i)
				a := msgFloat(b, sel("alphaValue"))
				// In content points from the top-left, as the frames are.
				r := msgConvertRectView(send(b, "superview"), sel("convertRect:toView:"), msgRect(b, sel("frame")), 0)
				h := msgRect(w.win, sel("frame")).Size.Height
				got := platform.Frame{X: r.Origin.X, Y: h - r.Origin.Y - r.Size.Height, Width: r.Size.Width, Height: r.Size.Height}
				t.Logf("%s: button %d alpha %v hidden %v at %v", label, i, a, sendBool(b, "isHidden"), got)
				if a > 0.01 {
					t.Errorf("%s: button %d alpha %v, want ≈0 over the drawn lights", label, i, a)
				}
				if got.Width != frames[i].Width || math.Abs(got.X-frames[i].X) > 0.5 || math.Abs(got.Y-frames[i].Y) > 0.5 {
					t.Errorf("%s: button %d at %v, want %v", label, i, got, frames[i])
				}
			}
		})
	}
	check("framed")

	sqOn(func() {
		send(w.win, "setAppearance:", uintptr(send(class("NSAppearance"), "appearanceNamed:", uintptr(nsString("NSAppearanceNameDarkAqua")))))
	})
	time.Sleep(300 * time.Millisecond)
	check("appearance")

	// A retro theme on and off again, as gwmSyncTrafficLights does.
	sqOn(func() { w.SetWindowButtonsHidden(true); w.SetSquareCorners(true) })
	time.Sleep(300 * time.Millisecond)
	sqOn(func() { w.SetSquareCorners(false); w.SetWindowButtonsHidden(false) })
	time.Sleep(300 * time.Millisecond)
	check("retro and back")

	sqOn(func() { send(w.win, "toggleFullScreen:", 0) })
	time.Sleep(2500 * time.Millisecond)
	sqOn(func() { send(w.win, "toggleFullScreen:", 0) })
	time.Sleep(2500 * time.Millisecond)
	check("full screen and back")

	sqOn(func() { send(w.win, "performMiniaturize:", 0) })
	time.Sleep(1000 * time.Millisecond)
	sqOn(func() { send(w.win, "deminiaturize:", 0) })
	time.Sleep(1000 * time.Millisecond)
	check("minimized and back")
}
