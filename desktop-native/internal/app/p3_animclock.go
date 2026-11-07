package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// p3ClockTick is one tick of bcb06f2b's shared animation clock
// (lib/animationClock.ts, ANIMATION_CLOCK_FPS = 25): the thinking orb, the
// shimmer labels and the sidebar working spinner all advance on the same
// 40ms grid, so together they cost one frame a tick rather than a frame at
// the display's rate each. The grid is anchored at the first time anything
// asks (p3ClockEpoch), so every instance is in phase with every other and a
// test's shots, whose clock starts at the wall time, stay the same.
const p3ClockTick = time.Second / n1AnimClockFPS

// p3ClockEpoch is the clock's origin; it is only read and set on the UI
// thread (builds and paints).
var p3ClockEpoch time.Time

// p3ClockSince is now on the clock, in nanoseconds since its origin.
func p3ClockSince(now time.Time) int64 {
	if p3ClockEpoch.IsZero() || now.Before(p3ClockEpoch) {
		p3ClockEpoch = now
	}
	return int64(now.Sub(p3ClockEpoch))
}

// p3ClockNext is how long from now until the clock's next tick.
func p3ClockNext(now time.Time) time.Duration {
	return p3ClockTick - time.Duration(p3ClockSince(now)%int64(p3ClockTick))
}

// p3ClockLoop is Element.Loop on the shared clock: the progress (0–1,
// linear) of a loop of period at the clock's last tick, asking for the
// next frame at its next tick instead of one per display refresh. It is
// for animations that change the view (an opacity, a colour), so each
// tick builds it.
func p3ClockLoop(c *ui.Context, period time.Duration) float32 {
	now := c.Now()
	tick := d1ClockTickOf(c) // d1_ambient.go: 10 fps behind another app
	c.After(d1ClockNextAt(now, tick))
	n := p3ClockSince(now)
	at := n - n%int64(tick)
	p := int64(max(period, time.Millisecond))
	return float32(at%p) / float32(p)
}

// p3ClockSpinner is ui.Spinner stepping on the shared clock: a spoke a
// twelfth of a turn every other tick (WorkingIndicator's frame advances
// on every other tick, ~80ms a frame), repainting without building the
// view. Like ui.Spinner it is as high as 1.25× the theme's font size, in
// its muted text colour.
func p3ClockSpinner(c *ui.Context) ui.Element {
	return mrBrailleSpinner(c) // mr_spinner.go: WorkingIndicator's braille frames
}
