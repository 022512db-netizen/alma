package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Two-finger sideways swipes on a trackpad go back and forward, as in a
// browser and T3Code's HistorySwipeNavigation. macOS only: AppKit sends
// swipeWithEvent: (KeyBack, KeyForward) for three-finger swipes alone, and
// elsewhere a tilt wheel can't be told from a touchpad. A circle peeks in
// from the edge as the fingers move and the arrow brightens once a lift
// would navigate.

const (
	swipeTrigger    = 120 // DIPs of sideways travel that navigate
	swipeAxisLock   = 8   // movement before the gesture picks an axis
	swipeDominance  = 2   // sideways travel must be this many times the vertical
	swipeDomFrom    = 30  // once the travel is past this
	swipeMomentumN  = 5
	swipeGap        = 150 * time.Millisecond // a pause this long starts a new gesture
	swipeIdleLift   = 220 * time.Millisecond // no events this long: the fingers lifted
	swipeIndicatorD = 45.5                   // size-14
)

type swipeKind uint8

const (
	swipeNone swipeKind = iota
	swipePending
	swipeTracking
	swipeIgnored
)

type swipeState struct {
	kind             swipeKind
	sumX, sumY       float32
	back             bool
	dist             float32
	travelX, travelY float32
	deltas           []float32
	y                float32
	last             time.Time
	// shown is what the indicator draws: kept after the gesture so it can
	// fade out where it was.
	shown     bool
	shownBack bool
	progress  float32
	tracking  bool
}

func swipeVertical(tx, ty float32) bool {
	return tx+ty >= swipeDomFrom && tx <= swipeDominance*ty
}

// swipeMomentumTail is macOS momentum after the fingers lift: each delta a
// near-constant fraction of the one before.
func swipeMomentumTail(d []float32) bool {
	if len(d) < swipeMomentumN {
		return false
	}
	r := d[len(d)-swipeMomentumN:]
	lo, hi := float32(2), float32(-1)
	for i, v := range r {
		if v <= 0 {
			return false
		}
		if i == 0 {
			continue
		}
		q := v / r[i-1]
		if q < 0.7 || q >= 1 {
			return false
		}
		lo, hi = min(lo, q), max(hi, q)
	}
	return hi-lo < 0.1
}

// feed takes a scroll event and reports whether the swipe took it, and
// the way to navigate when it ended one: -1 back, 1 forward.
func (s *swipeState) feed(ev ui.InputEvent, can func(back bool) bool) (took bool, nav int) {
	if !s.last.IsZero() && ev.Time.Sub(s.last) > swipeGap && s.kind != swipeTracking {
		s.kind = swipeNone
	}
	s.last = ev.Time
	if s.kind == swipeNone {
		if ev.Momentum || !ev.Precise || ev.Mods != 0 {
			s.kind = swipeIgnored
			return false, 0
		}
		s.kind, s.sumX, s.sumY, s.y = swipePending, 0, 0, ev.Y
	}
	switch s.kind {
	case swipeIgnored:
		return false, 0
	case swipePending:
		s.sumX += ev.DX
		s.sumY += ev.DY
		ax, ay := swipeAbs(s.sumX), swipeAbs(s.sumY)
		if ax+ay < swipeAxisLock {
			return false, 0
		}
		back := s.sumX < 0
		if ax <= ay || swipeVertical(ax, ay) || ev.ScrollsX || !can(back) {
			s.kind = swipeIgnored
			return false, 0
		}
		s.kind, s.back, s.dist, s.travelX, s.travelY, s.deltas = swipeTracking, back, ax, ax, ay, s.deltas[:0]
	default: // tracking
		if ev.Momentum || ev.DX == 0 && ev.DY == 0 {
			return true, s.release()
		}
		d := ev.DX
		if s.back {
			d = -d
		}
		s.travelX += swipeAbs(ev.DX)
		s.travelY += swipeAbs(ev.DY)
		if swipeVertical(s.travelX, s.travelY) {
			s.kind, s.tracking = swipeIgnored, false
			return true, 0
		}
		s.deltas = append(s.deltas, d)
		if n := len(s.deltas); n > swipeMomentumN {
			s.deltas = append(s.deltas[:0], s.deltas[n-swipeMomentumN:]...)
		}
		if swipeMomentumTail(s.deltas) {
			return true, s.release()
		}
		s.dist = max(0, s.dist+d)
	}
	s.shown, s.shownBack, s.tracking = true, s.back, true
	s.progress = min(1, s.dist/swipeTrigger)
	return true, 0
}

// release ends a tracked swipe: it navigates when it went far enough.
func (s *swipeState) release() int {
	nav := 0
	if s.kind == swipeTracking && s.dist >= swipeTrigger {
		nav = 1
		if s.back {
			nav = -1
		}
	}
	s.kind, s.tracking = swipeIgnored, false
	return nav
}

func swipeAbs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *App) swipeNav(nav int) {
	switch nav {
	case -1:
		a.goBack()
	case 1:
		a.goForward()
	}
}

// swipeHandle has the main pane take sideways swipes, with the indicator
// over its edge. It comes last among the pane's children.
func (a *App) swipeHandle(c *ui.Context, p *theme.Palette, pane ui.Element) {
	if runtime.GOOS != "darwin" && !swipeAnyOS {
		return
	}
	s := &a.swipe
	pane.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll {
			return false
		}
		took, nav := s.feed(ev, func(back bool) bool {
			if back {
				return a.canGoBack()
			}
			return a.canGoForward()
		})
		a.swipeNav(nav)
		return took
	})
	if s.tracking {
		if left := swipeIdleLift - c.Now().Sub(s.last); left > 0 {
			c.After(left)
		} else {
			a.swipeNav(s.release())
		}
	}
	if !s.shown {
		return
	}
	el := ui.Row(c.Key("swipe-ind")).Absolute().Top(max(0, s.y-swipeIndicatorD/2)).Size(swipeIndicatorD, swipeIndicatorD).
		Radius(swipeIndicatorD / 2).AlignItems(ui.Center).PassThrough()
	bg, fg := p.Muted, p.Foreground
	if p.Dark {
		bg, fg = ui.RGBA(0, 0, 0, 1), ui.RGBA(255, 255, 255, 1)
	}
	el.Background(bg)
	hidden := (1 - s.progress*0.5) * swipeIndicatorD
	icon := bpIArrowRight
	if s.shownBack {
		el.Left(0).Justify(ui.End).PaddingEnd(6.5)
		hidden = -hidden
		icon = bpIArrowLeft
	} else {
		el.Right(0).Justify(ui.Start).PaddingStart(6.5)
	}
	op := float32(1)
	if !s.tracking {
		op = 0
	}
	// Following the fingers moves at once; the fade out after a lift
	// eases out.
	if op = el.AnimateWith(swipeOpKey{}, op, 200*time.Millisecond, hdsEaseOut); op <= 0.001 && !s.tracking {
		s.shown = false
		return
	}
	el.Opacity(op).Translate(hidden, 0)
	ia := float32(0.4)
	if s.progress >= 1 {
		ia = 1
	}
	ia = el.AnimateWith(swipeArmKey{}, ia, 100*time.Millisecond, hdsEaseOut)
	el.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(fg.Alpha(ia))
	})
}

type (
	swipeOpKey  struct{}
	swipeArmKey struct{}
)

// swipeAnyOS lets tests take swipes off macOS.
var swipeAnyOS = false
