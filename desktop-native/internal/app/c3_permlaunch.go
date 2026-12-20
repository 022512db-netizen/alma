package app

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The permission overlay's launch (electron/main.ts accessibility:start-flow
// + animateOverlayLaunch): when the accessibility modal's Allow button
// starts the flow, the overlay appears at the button at 0.9 opacity and
// springs to its spot under System Settings — a critically damped spring,
// 1 − e^(−ωt)(1 + ωt) with ω = 2π/0.72s, on size and opacity, the centre
// on a quadratic curve through a point lifted above both ends, hard-cut at
// 0.72s. The tracker hands later targets to the running spring. The
// overlay is also kept out of Mission Control and the Window menu.

const (
	c3PermLaunchResponse = 0.72 // seconds
	c3PermLaunchWait     = 600 * time.Millisecond
	c3PermLaunchPoll     = 80 * time.Millisecond
	c3PermLaunchTick     = time.Second / 120 // a step each refresh of a ProMotion display, not every other one
	c3PermSourceFresh    = 5 * time.Second
)

type c3PermLaunchState struct {
	mu        sync.Mutex
	src       *mygo.Rectangle // the pending source rect, in screen points
	srcAt     time.Time
	active    bool
	gen       int
	target    mygo.Rectangle
	hasTarget bool
}

var c3PermLaunch c3PermLaunchState

// c3PermScreenRect is the sender window's bounds + the local rect, at
// least 40×20.
func c3PermScreenRect(win mygo.Rectangle, local ui.Rect) mygo.Rectangle {
	return mygo.Rectangle{
		X:      int(math.Round(float64(win.X) + float64(local.X))),
		Y:      int(math.Round(float64(win.Y) + float64(local.Y))),
		Width:  max(40, int(math.Round(float64(local.W)))),
		Height: max(20, int(math.Round(float64(local.H)))),
	}
}

// c3PermSetSource records the clicked button (local to win) as the next
// overlay's launch source. It reads the window, so it runs off the frame.
func c3PermSetSource(win *mygo.Window, local ui.Rect) {
	if win == nil || win.IsDestroyed() || local.W <= 0 {
		return
	}
	r := c3PermScreenRect(win.ContentBounds(), local)
	l := &c3PermLaunch
	l.mu.Lock()
	l.src, l.srcAt = &r, time.Now()
	l.mu.Unlock()
}

// c3PermFrom is start-flow with a sourceFrame: the button's rect in a's
// window, then the request.
func (a *App) c3PermFrom(local ui.Rect, request func()) {
	c3PermSetSource(a.win, local)
	request()
}

func c3PermTakeSource() (mygo.Rectangle, bool) {
	l := &c3PermLaunch
	l.mu.Lock()
	defer l.mu.Unlock()
	src, at := l.src, l.srcAt
	l.src = nil
	if src == nil || time.Since(at) > c3PermSourceFresh {
		return mygo.Rectangle{}, false
	}
	return *src, true
}

// c3PermLaunchFrame is the spring's frame t seconds in: bounds and opacity.
func c3PermLaunchFrame(src, dst mygo.Rectangle, t float64) (mygo.Rectangle, float64) {
	if t >= c3PermLaunchResponse {
		return dst, 1
	}
	omega := 2 * math.Pi / c3PermLaunchResponse
	p := 1 - math.Exp(-omega*t)*(1+omega*t)
	p = min(max(p, 0), 1)
	w := float64(src.Width) + float64(dst.Width-src.Width)*p
	h := float64(src.Height) + float64(dst.Height-src.Height)*p
	sx, sy := float64(src.X)+float64(src.Width)/2, float64(src.Y)+float64(src.Height)/2
	ex, ey := float64(dst.X)+float64(dst.Width)/2, float64(dst.Y)+float64(dst.Height)/2
	lift := min(140, max(44, math.Hypot(ex-sx, ey-sy)*0.18))
	mx, my := (sx+ex)/2, min(sy, ey)-lift
	inv := 1 - p
	cx := inv*inv*sx + 2*inv*p*mx + p*p*ex
	cy := inv*inv*sy + 2*inv*p*my + p*p*ey
	return mygo.Rectangle{
		X: int(math.Round(cx - w/2)), Y: int(math.Round(cy - h/2)),
		Width: int(math.Round(w)), Height: int(math.Round(h)),
	}, 0.9 + 0.1*p
}

// c3PermLaunchRetarget hands the tracker's target to a running launch; it
// reports whether one took it (then the tracker must not move the window).
func c3PermLaunchRetarget(t mygo.Rectangle) bool {
	l := &c3PermLaunch
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.active {
		return false
	}
	l.target, l.hasTarget = t, true
	return true
}

// c3PermLaunchStart runs on the main thread right after gwmPermOpen made w.
func c3PermLaunchStart(w *mygo.Window) {
	w.SetHiddenInMissionControl(true) // hiddenInMissionControl + excludedFromShownWindowsMenu
	src, ok := c3PermTakeSource()
	if !ok {
		return
	}
	l := &c3PermLaunch
	l.mu.Lock()
	l.gen++
	gen := l.gen
	l.active, l.hasTarget = true, false
	l.mu.Unlock()
	w.SetBounds(src)
	w.SetOpacity(0.9)
	w.ShowInactive() // keeps System Settings frontmost
	live := func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.gen == gen && gwmPerm.win == w && !w.IsDestroyed()
	}
	finish := func() {
		l.mu.Lock()
		if l.gen == gen {
			l.active = false
		}
		l.mu.Unlock()
	}
	go func() {
		defer finish()
		// The first target: Settings within 600ms, else the overlay's size
		// centred on the source.
		deadline := time.Now().Add(c3PermLaunchWait)
		for {
			l.mu.Lock()
			has := l.hasTarget
			l.mu.Unlock()
			if has {
				break
			}
			if frame, ok := gwmPermLocate(); ok {
				c3PermLaunchSetTarget(gen, gwmPermTarget(frame))
				break
			}
			if time.Now().After(deadline) {
				cx, cy := src.X+src.Width/2, src.Y+src.Height/2
				c3PermLaunchSetTarget(gen, mygo.Rectangle{X: cx - gwmPermW/2, Y: cy - gwmPermH/2, Width: gwmPermW, Height: gwmPermH})
				break
			}
			time.Sleep(c3PermLaunchPoll)
		}
		start := time.Now()
		tick := time.NewTicker(c3PermLaunchTick)
		defer tick.Stop()
		for {
			if !live() {
				return
			}
			el := time.Since(start).Seconds()
			l.mu.Lock()
			dst := l.target
			l.mu.Unlock()
			r, op := c3PermLaunchFrame(src, dst, el)
			w.Update(func() {
				if !live() {
					return
				}
				w.SetBounds(r)
				w.SetOpacity(op)
			})
			if el >= c3PermLaunchResponse {
				return
			}
			<-tick.C
		}
	}()
}

// c3PermLaunchSetTarget sets the first target unless the tracker already
// handed one over.
func c3PermLaunchSetTarget(gen int, t mygo.Rectangle) {
	l := &c3PermLaunch
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gen == gen && !l.hasTarget {
		l.target, l.hasTarget = t, true
	}
}
