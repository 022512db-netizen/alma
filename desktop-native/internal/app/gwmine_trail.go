package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The Win98 drag trail: electron/win98-trail.ts. Dragging the main window
// under the win98 theme stamps the frame captured at drag start onto a
// display-sized, click-through overlay at every 6px it passed through;
// 700ms after the drag ends the pile un-paints oldest first.

const (
	gwmTrailQuiet  = 250 * time.Millisecond
	gwmTrailLinger = 700 * time.Millisecond
	gwmTrailStep   = 6
	gwmTrailErase  = 28 * time.Millisecond
)

type gwmTrail struct {
	a       *App
	main    *mygo.Window
	overlay *mygo.Window

	inSession, frameReady bool
	origin                mygo.Rectangle // the overlay's display bounds
	last                  mygo.Rectangle // the last stamped bounds
	img                   *ui.Bitmap
	stamps                []mygo.Rectangle
	erased                int // stamps[:erased] are gone
	erasing               bool
	gen                   int // bumps on every move; stale timers see it
}

var gwmTrailFor = map[*mygo.Window]*gwmTrail{}

// gwmTrailOn is the gate: win98 exactly (not the retro family) and
// themeConfig.win98Trail not false.
func (a *App) gwmTrailOn() bool {
	if a.gwmRetroName(gwmDarkNow(a)) != "win98" {
		return false
	}
	v, ok := a.settingAt("themeConfig.win98Trail").(bool)
	return !ok || v
}

// gwmDark is the palette's dark flag from the last main frame.
var gwmDark bool

func gwmDarkNow(*App) bool { return gwmDark }

// gwmTrailAttach hooks the main window once.
func (a *App) gwmTrailAttach() {
	w := a.win
	if w == nil || gwmTrailFor[w] != nil {
		return
	}
	t := &gwmTrail{a: a, main: w}
	gwmTrailFor[w] = t
	w.OnMove(t.moved)
	w.OnClosed(func() {
		if t.overlay != nil {
			t.overlay.Destroy()
			t.overlay = nil
		}
		delete(gwmTrailFor, w)
	})
}

// later runs fn on the main thread after d, unless a later move came.
func (t *gwmTrail) later(d time.Duration, fn func()) {
	gen := t.gen
	time.AfterFunc(d, func() {
		postMainVia(t.main, func() {
			if t.gen == gen {
				fn()
			}
		})
	})
}

// postMainVia runs fn on the main thread without redrawing w.
func postMainVia(w *mygo.Window, fn func()) {
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Update(fn) // Update's redraw of an unchanged main frame is cheap
}

func (t *gwmTrail) ensureOverlay() *mygo.Window {
	if t.overlay != nil && !t.overlay.IsDestroyed() {
		return t.overlay
	}
	var ov *mygo.Window
	ov = mygo.NewWindow(mygo.WindowOptions{
		Title: "Alma", Width: 100, Height: 100, Hidden: true,
		Frameless: true, Transparent: true, DisableResize: true, DisableMove: true,
		DisableShadow: true, SkipTaskbar: true, DisableFullScreen: true,
		Content: ui.View(func(c *ui.Context) { t.draw(c) }),
	})
	ov.SetIgnoreMouseEvents(true)
	t.overlay = ov
	return ov
}

func (t *gwmTrail) draw(c *ui.Context) {
	// The root paints the theme's background unless told otherwise: the
	// display-sized overlay then covered the screen in white (dark grey in
	// dark mode) behind the dragged window.
	c.Root().Background(ui.Transparent)
	if t.img == nil {
		return
	}
	ui.Box(c).Fill().Children(func() {
		for i := t.erased; i < len(t.stamps); i++ {
			s := t.stamps[i]
			ui.Image(c.Key(i), t.img).Absolute().
				Left(float32(s.X-t.origin.X)).Top(float32(s.Y-t.origin.Y)).
				Size(float32(s.Width), float32(s.Height))
		}
	})
}

func (t *gwmTrail) begin(b mygo.Rectangle) {
	t.inSession, t.frameReady, t.erasing = true, false, false
	t.last = b
	d := mygo.Screen.DisplayMatching(b)
	t.origin = d.Bounds
	ov := t.ensureOverlay()
	t.img, t.stamps, t.erased = nil, nil, 0
	ov.SetBounds(d.Bounds)
	ov.ShowInactive()
	// Electron's mainWin.moveAbove(overlay): the overlay goes right under
	// the main window, which keeps the keyboard.
	ov.OrderBelow(t.main)
	go func() {
		png, err := t.main.CapturePage()
		if err != nil {
			return
		}
		bm, err := ui.DecodeBitmap(png)
		if err != nil {
			return
		}
		postMainVia(t.main, func() {
			if !t.inSession {
				return
			}
			t.img, t.frameReady = bm, true
			t.overlay.Invalidate()
		})
	}()
}

func (t *gwmTrail) end() {
	t.inSession, t.frameReady = false, false
	t.later(gwmTrailLinger, func() {
		if t.overlay == nil {
			return
		}
		if len(t.stamps)-t.erased <= 0 {
			t.finishErase()
			return
		}
		t.erasing = true
		per := max(1, int(math.Ceil(float64(len(t.stamps))/24)))
		var step func()
		step = func() {
			if !t.erasing {
				return
			}
			t.erased = min(len(t.stamps), t.erased+per)
			t.overlay.Invalidate()
			if t.erased < len(t.stamps) {
				t.later(gwmTrailErase, step)
			} else {
				t.finishErase()
			}
		}
		step()
	})
}

func (t *gwmTrail) finishErase() {
	t.erasing = false
	t.stamps, t.erased, t.img = nil, 0, nil
	if !t.inSession && t.overlay != nil {
		t.overlay.Hide()
	}
}

func (t *gwmTrail) moved() {
	w := t.main
	if w.IsDestroyed() {
		return
	}
	if !t.inSession && !t.a.gwmTrailOn() {
		return
	}
	if w.IsFullScreen() || w.IsMaximized() {
		return
	}
	b := w.Bounds()
	t.gen++
	if !t.inSession {
		t.begin(b)
	} else {
		// A top/left resize moves too: a size change is not a drag.
		if b.Width != t.last.Width || b.Height != t.last.Height {
			t.end()
			return
		}
		dx, dy := float64(b.X-t.last.X), float64(b.Y-t.last.Y)
		dist := math.Hypot(dx, dy)
		if t.frameReady && dist >= gwmTrailStep {
			// Previous positions only: the live window is never under a
			// copy of itself.
			steps := int(dist / gwmTrailStep)
			for k := 0; k < steps; k++ {
				f := float64(k) / float64(steps)
				t.stamps = append(t.stamps, mygo.Rectangle{
					X: t.last.X + int(math.Round(dx*f)), Y: t.last.Y + int(math.Round(dy*f)),
					Width: b.Width, Height: b.Height,
				})
			}
			t.last = b
			t.overlay.Invalidate()
		}
	}
	t.later(gwmTrailQuiet, t.end)
}
