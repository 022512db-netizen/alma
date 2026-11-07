package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// .activity-avatar-alive: activity-avatar-breathe, 1.6s ease-in-out
// infinite, on the live phase's avatar while that phase works. The
// animated box-shadow replaces Tailwind's ring: on top a pulse of
// rgba(148,163,184) hugging the circle, spread 0 → 4px and alpha .35 →
// .12 at 50% and back, each half eased ease-in-out; under it a 2px ring of
// var(--background). Behind another app it holds its frame
// (.alma-window-inactive: paused); with reduced motion it is none.

const m1BreathePeriod = 1600 * time.Millisecond

var m1BreatheEase = ui.CubicBezier(.42, 0, .58, 1)

type m1BreatheKey struct{}

// m1BreatheAt is the pulse's spread and alpha at linear progress t (0-1)
// through the keyframes.
func m1BreatheAt(t float32) (spread, alpha float32) {
	k := t * 2
	if k > 1 {
		k = 2 - k
	}
	k = m1BreatheEase(k)
	return 4 * k, .35 + (.12-.35)*k
}

// m1AvatarBreathe paints the breathe on the alive avatar b. ringed says
// the stacked ring is on b already; otherwise the keyframes' ring is added
// here, under the pulse (mygo paints shadows in the order added, CSS its
// first on top).
func m1AvatarBreathe(c *ui.Context, b ui.Element, bg ui.Color, ringed bool) {
	if c.Preferences().ReduceMotion {
		return
	}
	if !ringed {
		b.Shadow(0, 0, 0, 2, bg)
	}
	spread, alpha := m1BreatheAt(m1PausedProgress(c, b, m1BreatheKey{}, m1BreathePeriod))
	b.Shadow(0, 0, 0, spread, ui.RGBA(148, 163, 184, alpha))
}
