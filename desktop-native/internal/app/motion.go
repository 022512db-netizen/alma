package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The timing functions the Electron build animates with: CSS's ease
// (tw-animate-css's default), and Tailwind's ease-out, ease-in-out and
// default transition curve.
var (
	cssEase     = ui.CubicBezier(.25, .1, .25, 1)
	twEaseOut   = ui.CubicBezier(0, 0, .2, 1)
	twEaseInOut = ui.CubicBezier(.4, 0, .2, 1)
	twDefault   = twEaseInOut
)

const (
	radixDuration  = 150 * time.Millisecond // tw-animate-css --tw-duration
	dialogDuration = 200 * time.Millisecond // Dialog's transition-all duration-200
)

// presence keeps a panel built while it plays its exit, as Radix's
// Presence keeps data-state=closed content mounted until its animation
// ends. Call shown once a frame, before building the panel.
type presence struct {
	was, leaving, entering bool
}

type presenceKey struct{}

// shown reports whether the panel is to be built this frame: while open,
// and while it leaves after.
func (s *presence) shown(open bool) bool {
	switch {
	case open:
		s.leaving = false
	case s.was:
		s.leaving = true
	}
	s.entering = open && !s.was
	s.was = open
	return open || s.leaving
}

// progress returns how far in the panel is, 0 gone to 1 in place, moving
// over d along ease, and ends the exit once it is gone.
func (s *presence) progress(panel ui.Element, open bool, d time.Duration, ease ui.Easing) float32 {
	if s.entering {
		panel.Jump(presenceKey{}, 0)
	}
	target := float32(0)
	if open {
		target = 1
	}
	v := panel.AnimateWith(presenceKey{}, target, d, ease)
	if !open && panel.Settled(presenceKey{}) {
		s.leaving = false
	}
	return v
}

// radix plays tw-animate-css's animate-in / animate-out as Radix content
// uses them: fade-in-0 zoom-in-95 slide-in-from-(dx, dy) in, fade-out-0
// zoom-out-95 out, 150ms ease each, scaled around (ox, oy), the fraction
// of the panel Radix puts its transform-origin at (the anchor's side).
func (s *presence) radix(panel ui.Element, open bool, dx, dy, ox, oy float32) {
	v := s.progress(panel, open, radixDuration, cssEase)
	sc := .95 + .05*v
	panel.TransformOrigin(ox, oy).Opacity(v).Scale(sc, sc)
	if open && v < 1 {
		panel.Translate(dx*(1-v), dy*(1-v))
	}
}

// slide is 2 spacing units, the slide-in-from-*-2 distance.
const slide = 2 * 3.25

// colorFade is transition-colors (and transition-all's colors) over d,
// along Tailwind's default curve: backgrounds and borders.
func colorFade(d time.Duration) ui.ElementTransition {
	return ui.ElementTransition{Duration: d, Ease: twDefault, Colors: true}
}

// fadeColor moves a color the element paints itself, as its text, to c
// as transition-colors does.
func fadeColor(e ui.Element, key any, c ui.Color, d time.Duration) ui.Color {
	return e.AnimateColor(key, c, ui.Animation{Duration: d, Ease: twDefault})
}

// fadeValue moves an animated property, as opacity, to v as
// transition-all does.
func fadeValue(e ui.Element, key any, v float32, d time.Duration) float32 {
	return e.AnimateWith(key, v, d, twDefault)
}

const (
	hoverDuration = 150 * time.Millisecond // Tailwind's default transition duration
	rowDuration   = 200 * time.Millisecond // the sidebar row's duration-200
)

type (
	fgKey    struct{}
	dimKey   struct{}
	scaleKey struct{}
)
