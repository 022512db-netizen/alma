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

// Entering macOS full screen after SetTrafficLightFrames must restore the
// native button size (fittingSize) so AppKit's full-screen title bar does
// not render squished or misaligned traffic lights (Discord: wjxiaoyun),
// and leaving full screen must restore the custom frames.
func TestTlFullScreenNativeSizeAndRestore(t *testing.T) {
	// Capture native full-screen button geometry from a vanilla hidden-titlebar window.
	var nativeFrames [3]NSRect
	var nativeContainerH float64
	vanilla := fsNew(t, platform.WindowOptions{X: 100, Y: 100, Width: 900, Height: 600})
	fsEnter(t, vanilla)
	sqOn(func() {
		for i := uintptr(0); i < 3; i++ {
			b := send(vanilla.win, "standardWindowButton:", i)
			nativeFrames[i] = msgRect(b, sel("frame"))
		}
		b0 := send(vanilla.win, "standardWindowButton:", 0)
		container := send(send(b0, "superview"), "superview")
		nativeContainerH = msgRect(container, sel("frame")).Size.Height
	})
	sqOn(func() { vanilla.SetFullScreen(false) })
	if !fsWait(func() bool { return !vanilla.IsFullScreen() }) {
		t.Fatal("vanilla window stayed full screen")
	}
	time.Sleep(600 * time.Millisecond)

	cases := []struct {
		name      string
		initial   []platform.Frame
		inFS      []platform.Frame // optional update queued while in full screen
		wantAfter []platform.Frame
	}{
		{
			name: "classic_9.75",
			initial: []platform.Frame{
				{X: 16.25, Y: 17.875, Width: 9.75, Height: 9.75},
				{X: 32.5, Y: 17.875, Width: 9.75, Height: 9.75},
				{X: 48.75, Y: 17.875, Width: 9.75, Height: 9.75},
			},
			wantAfter: []platform.Frame{
				{X: 16.25, Y: 17.875, Width: 9.75, Height: 9.75},
				{X: 32.5, Y: 17.875, Width: 9.75, Height: 9.75},
				{X: 48.75, Y: 17.875, Width: 9.75, Height: 9.75},
			},
		},
		{
			name: "zoomed_non_square_and_updated_in_fs",
			initial: []platform.Frame{
				{X: 20, Y: 20, Width: 18, Height: 12},
				{X: 45, Y: 20, Width: 18, Height: 12},
				{X: 70, Y: 20, Width: 18, Height: 12},
			},
			inFS: []platform.Frame{
				{X: 17, Y: 18, Width: 11, Height: 11},
				{X: 35, Y: 18, Width: 11, Height: 11},
				{X: 53, Y: 18, Width: 11, Height: 11},
			},
			wantAfter: []platform.Frame{
				{X: 17, Y: 18, Width: 11, Height: 11},
				{X: 35, Y: 18, Width: 11, Height: 11},
				{X: 53, Y: 18, Width: 11, Height: 11},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := fsNew(t, platform.WindowOptions{
				X: 100, Y: 100, Width: 900, Height: 600,
				TrafficLightPosition: &platform.Point{X: 19, Y: 21},
			})
			sqOn(func() {
				w.Show()
				send(w.win, "makeKeyAndOrderFront:", 0)
				w.SetTrafficLightFrames(tc.initial)
			})
			time.Sleep(300 * time.Millisecond)

			fsEnter(t, w)

			checkNativeInFS := func(stage string) {
				t.Helper()
				sqOn(func() {
					b0 := send(w.win, "standardWindowButton:", 0)
					container := send(send(b0, "superview"), "superview")
					ch := msgRect(container, sel("frame")).Size.Height
					if math.Abs(ch-nativeContainerH) > 0.5 {
						t.Errorf("%s: container height %v, want native %v", stage, ch, nativeContainerH)
					}
					for i := uintptr(0); i < 3; i++ {
						b := send(w.win, "standardWindowButton:", i)
						f := msgRect(b, sel("frame"))
						fit := msgSize(b, sel("fittingSize"))
						a := msgFloat(b, sel("alphaValue"))
						t.Logf("%s: btn[%d] frame=%+v fit=%+v alpha=%.3f native=%+v", stage, i, f, fit, a, nativeFrames[i])
						if f.Size != fit {
							t.Errorf("%s: btn[%d] size %+v, want native fittingSize %+v", stage, i, f.Size, fit)
						}
						if f != nativeFrames[i] {
							t.Errorf("%s: btn[%d] frame %+v, want native %+v", stage, i, f, nativeFrames[i])
						}
						if a < 0.99 {
							t.Errorf("%s: btn[%d] alpha %v, want 1.0 in full screen", stage, i, a)
						}
					}
				})
			}

			checkNativeInFS("in_fs")

			// Title, appearance and SetTrafficLightFrames updates while in full screen
			// must not shrink or fade the full-screen buttons.
			sqOn(func() {
				w.SetTitle("Updated In Full Screen")
				send(w.win, "setAppearance:", uintptr(send(class("NSAppearance"), "appearanceNamed:", uintptr(nsString("NSAppearanceNameDarkAqua")))))
				if tc.inFS != nil {
					w.SetTrafficLightFrames(tc.inFS)
				}
			})
			time.Sleep(300 * time.Millisecond)
			checkNativeInFS("in_fs_after_updates")

			sqOn(func() { w.SetFullScreen(false) })
			if !fsWait(func() bool { return !w.IsFullScreen() }) {
				t.Fatal("still full screen")
			}
			time.Sleep(800 * time.Millisecond)

			sqOn(func() {
				h := msgRect(w.win, sel("frame")).Size.Height
				for i := uintptr(0); i < 3; i++ {
					b := send(w.win, "standardWindowButton:", i)
					a := msgFloat(b, sel("alphaValue"))
					r := msgConvertRectView(send(b, "superview"), sel("convertRect:toView:"), msgRect(b, sel("frame")), 0)
					got := platform.Frame{X: r.Origin.X, Y: h - r.Origin.Y - r.Size.Height, Width: r.Size.Width, Height: r.Size.Height}
					want := tc.wantAfter[i]
					t.Logf("after_fs: btn[%d] alpha=%.4f at %+v want %+v", i, a, got, want)
					if a > 0.01 {
						t.Errorf("after_fs: btn[%d] alpha %v, want ≈0", i, a)
					}
					if math.Abs(got.Width-want.Width) > 0.5 || math.Abs(got.Height-want.Height) > 0.5 ||
						math.Abs(got.X-want.X) > 0.5 || math.Abs(got.Y-want.Y) > 0.5 {
						t.Errorf("after_fs: btn[%d] at %+v, want %+v", i, got, want)
					}
				}
			})
		})
	}
}

// A window with custom TrafficLightPosition (without SetTrafficLightFrames)
// keeps native full-screen geometry and restores TrafficLightPosition on exit.
func TestTlFullScreenPositionOnlyRestore(t *testing.T) {
	pos := &platform.Point{X: 19, Y: 21}
	w := fsNew(t, platform.WindowOptions{
		X: 100, Y: 100, Width: 900, Height: 600,
		TrafficLightPosition: pos,
	})
	sqOn(func() {
		w.Show()
		send(w.win, "makeKeyAndOrderFront:", 0)
	})
	time.Sleep(300 * time.Millisecond)

	var beforeH float64
	sqOn(func() {
		b0 := send(w.win, "standardWindowButton:", 0)
		beforeH = msgRect(send(send(b0, "superview"), "superview"), sel("frame")).Size.Height
	})

	fsEnter(t, w)
	sqOn(func() {
		b0 := send(w.win, "standardWindowButton:", 0)
		ch := msgRect(send(send(b0, "superview"), "superview"), sel("frame")).Size.Height
		if ch >= beforeH {
			t.Errorf("in_fs: container height %v, want native (< windowed %v)", ch, beforeH)
		}
		for i := uintptr(0); i < 3; i++ {
			b := send(w.win, "standardWindowButton:", i)
			if got, want := msgRect(b, sel("frame")).Size, msgSize(b, sel("fittingSize")); got != want {
				t.Errorf("in_fs: btn[%d] size %+v, want %+v", i, got, want)
			}
		}
	})

	sqOn(func() { w.SetFullScreen(false) })
	if !fsWait(func() bool { return !w.IsFullScreen() }) {
		t.Fatal("still full screen")
	}
	time.Sleep(800 * time.Millisecond)
	sqOn(func() {
		x, y := TestTrafficLights(uintptr(w.win))
		if math.Abs(x-float64(pos.X)) > 0.5 || math.Abs(y-float64(pos.Y)) > 0.5 {
			t.Errorf("after_fs: traffic lights at (%v, %v), want (%v, %v)", x, y, pos.X, pos.Y)
		}
	})
}

// Deterministic delegate-level test of the full-screen entry transition
// guards: windowWillEnterFullScreen: restores native button sizes without
// flashing opaque, blocks mid-transition re-shrinking, and
// windowDidFailToEnterFullScreen: restores either custom frames or
// TrafficLightPosition.
func TestTlFullScreenTransitionGuards(t *testing.T) {
	w := fsNew(t, platform.WindowOptions{
		X: 100, Y: 100, Width: 900, Height: 600,
		TrafficLightPosition: &platform.Point{X: 19, Y: 21},
	})
	frames := []platform.Frame{
		{X: 16.25, Y: 17.875, Width: 9.75, Height: 9.75},
		{X: 32.5, Y: 17.875, Width: 9.75, Height: 9.75},
		{X: 48.75, Y: 17.875, Width: 9.75, Height: 9.75},
	}
	updated := []platform.Frame{
		{X: 18, Y: 19, Width: 11, Height: 11},
		{X: 36, Y: 19, Width: 11, Height: 11},
		{X: 54, Y: 19, Width: 11, Height: 11},
	}
	sqOn(func() {
		w.Show()
		w.SetTrafficLightFrames(frames)

		// Begin full-screen transition: buttons must return to native size
		// immediately while staying at trafficFrameAlpha until AppKit reveals them.
		send(w.delegate, "windowWillEnterFullScreen:", 0)
		if !w.enteringFullScreen {
			t.Fatal("enteringFullScreen false after windowWillEnterFullScreen:")
		}
		for i := uintptr(0); i < 3; i++ {
			b := send(w.win, "standardWindowButton:", i)
			if got, want := msgRect(b, sel("frame")).Size, msgSize(b, sel("fittingSize")); got != want {
				t.Errorf("willEnter: btn[%d] size %+v, want %+v", i, got, want)
			}
			if a := msgFloat(b, sel("alphaValue")); math.Abs(a-trafficFrameAlpha) > 1e-4 {
				t.Errorf("willEnter: btn[%d] alpha %v, want %v (no opaque flash)", i, a, trafficFrameAlpha)
			}
		}

		// Layout/title/frame updates during transition must not shrink the buttons.
		w.SetTitle("Transitioning")
		w.layoutTrafficLights()
		w.SetTrafficLightFrames(updated)
		for i := uintptr(0); i < 3; i++ {
			b := send(w.win, "standardWindowButton:", i)
			if got, want := msgRect(b, sel("frame")).Size, msgSize(b, sel("fittingSize")); got != want {
				t.Errorf("midTransition: btn[%d] size %+v, want %+v", i, got, want)
			}
		}

		// Failed entry restores the latest custom frames.
		send(w.delegate, "windowDidFailToEnterFullScreen:", uintptr(w.win))
		if w.enteringFullScreen {
			t.Fatal("enteringFullScreen still true after failure")
		}
		for i := uintptr(0); i < 3; i++ {
			b := send(w.win, "standardWindowButton:", i)
			f := msgRect(b, sel("frame"))
			if math.Abs(f.Size.Width-updated[i].Width) > 0.5 || math.Abs(f.Size.Height-updated[i].Height) > 0.5 {
				t.Errorf("afterFail: btn[%d] size %+v, want %vx%v", i, f.Size, updated[i].Width, updated[i].Height)
			}
		}

		// Clearing frames mid-transition and failing must restore opaque native buttons at TrafficLightPosition.
		send(w.delegate, "windowWillEnterFullScreen:", 0)
		w.SetTrafficLightFrames(nil)
		send(w.delegate, "windowDidFailToEnterFullScreen:", uintptr(w.win))
		for i := uintptr(0); i < 3; i++ {
			b := send(w.win, "standardWindowButton:", i)
			if a := msgFloat(b, sel("alphaValue")); a < 0.99 {
				t.Errorf("afterFailNil: btn[%d] alpha %v, want 1.0", i, a)
			}
			if got, want := msgRect(b, sel("frame")).Size, msgSize(b, sel("fittingSize")); got != want {
				t.Errorf("afterFailNil: btn[%d] size %+v, want %+v", i, got, want)
			}
		}
		x, y := TestTrafficLights(uintptr(w.win))
		if math.Abs(x-19) > 0.5 || math.Abs(y-21) > 0.5 {
			t.Errorf("afterFailNil: traffic lights at (%v, %v), want (19, 21)", x, y)
		}
	})
}
