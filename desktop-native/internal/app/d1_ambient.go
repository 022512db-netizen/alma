package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Ambient motion (2cdc7e3e, src/lib/ambientMotion.ts + animationClock.ts):
// the policy for the looping "busy" decorations.
//
//   - While the window is not focused (Alma behind another app), every
//     frame an endless animation draws is a whole-window recomposite at the
//     display's rate. Electron sets alma-window-inactive: the shimmer drops
//     back to its plain label, the working dot grid and the herdr busy
//     sprite hold their frame, and the shared clock slows from 25 to 10 fps.
//     Here a view reads c.WindowFocused() (mygo builds it again when that
//     changes) and asks for no frames for what rests.
//   - The shimmer is a continuous sweep (no steps), every label on one phase:
//     the shared clock's origin, as Electron pins each sweep's start time to
//     the document timeline.
//   - prefers-reduced-motion stops the shimmer.

// d1ClockInactiveFPS is ANIMATION_CLOCK_INACTIVE_FPS.
const d1ClockInactiveFPS = 10

// d1Active reports whether the window has the keyboard focus.
func d1Active(c *ui.Context) bool { return c.WindowFocused() }

// d1ClockTickOf is the shared clock's tick for this window: 40ms (25 fps)
// while it is focused, 100ms (10 fps) behind another app.
func d1ClockTickOf(c *ui.Context) time.Duration {
	if d1Active(c) {
		return p3ClockTick
	}
	return time.Second / d1ClockInactiveFPS
}

// d1ClockNextAt is how long from now until the next tick of a clock of
// the given tick, on the shared origin.
func d1ClockNextAt(now time.Time, tick time.Duration) time.Duration {
	return tick - time.Duration(p3ClockSince(now)%int64(tick))
}

// d1ShimmerPeriod is shimmerTextSweep's duration.
const d1ShimmerPeriod = 2 * time.Second

// d1ShimmerPhase is a .shimmer-text-active label's sweep (0–1, linear,
// continuous) on the shared phase, asking for the next frame of the
// endless animations (ui's LoopFrame, 30 a second); ok is false where the
// label is plain: the window in the background or the desktop asking for
// less motion. Each frame builds the whole window again: one a refresh
// kept a working herdr agent's window rebuilding 120 times a second on
// ProMotion for as long as it worked (X: susie3306).
func d1ShimmerPhase(c *ui.Context) (ph float32, ok bool) {
	if !d1Active(c) || c.Preferences().ReduceMotion {
		return 0, false
	}
	c.LoopFrame()
	n := p3ClockSince(c.Now())
	return float32(n%int64(d1ShimmerPeriod)) / float32(d1ShimmerPeriod), true
}

// d1PausedLoop is Element.Loop with animation-play-state: paused while the
// window is in the background: the value holds where it was and no frame
// is asked for. On focus the loop goes on from the held frame.
func d1PausedLoop(c *ui.Context, e ui.Element, key any, period time.Duration, ease ui.Easing) float32 {
	return m1PausedLoop(c, e, key, period, ease) // m1_loop.go: resumes from the held frame, no jump
}

// d1PingPulses is .herdr-blocked-ping's iteration count.
const d1PingPulses = 4

type d1PingKey struct{}

// d1BlockedPing is how far through its pulse the herdr "needs input" ping
// is (0–1), counting from when the dot started waiting; ok is false once
// its 4 pulses are over (the still dot remains) or under reduced motion
// (motion-reduce:hidden).
func d1BlockedPing(c *ui.Context, e ui.Element, id ...string) (v float32, ok bool) {
	start := ui.Local(e, d1PingKey{}, func() time.Time { return c.Now() })
	if len(id) > 0 && id[0] != "" {
		at := m1PingStart(c, id[0]) // m1_ping.go: keyed by the dot's id, not its place
		start = &at
	}
	if c.Preferences().ReduceMotion {
		return 0, false
	}
	el := c.Now().Sub(*start)
	if el >= d1PingPulses*time.Second {
		return 0, false
	}
	c.AnimationFrame()
	return float32(el%time.Second) / float32(time.Second), true
}

// d1OrbDrawSlow is the thinking orb on the 10 fps clock, light and dark;
// funcs, not closures, so a frame allocates nothing (chatview_orb.go).
var d1OrbDrawSlow = [2]func(pt *ui.Painter, r ui.Rect){
	func(pt *ui.Painter, r ui.Rect) { cvOrbDraw(pt, r, false, time.Second/d1ClockInactiveFPS) },
	func(pt *ui.Painter, r ui.Rect) { cvOrbDraw(pt, r, true, time.Second/d1ClockInactiveFPS) },
}
