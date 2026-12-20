package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// m1PausedLoop is a CSS infinite animation under animation-play-state:
// paused while the window is in the background (.alma-window-inactive):
// its clock counts only the time it ran, so it holds its frame behind
// another app and on focus goes on from that frame, as Chrome's does,
// where Element.Loop's wall clock would jump ahead by the time away.
func m1PausedLoop(c *ui.Context, e ui.Element, key any, period time.Duration, ease ui.Easing) float32 {
	return ease(m1PausedProgress(c, e, key, period))
}

// m1PausedClock is one animation's run time: ran is what it ran before
// at, the moment it last resumed, zero while it is paused.
type m1PausedClock struct {
	ran time.Duration
	at  time.Time
}

type m1PausedClockKey struct{ k any }

// m1PausedProgress is the linear progress (0-1) of the paused-capable
// loop through its period, asking for the next frame of the endless
// animations (ui's LoopFrame, 30 a second) while it runs, as Element.Loop
// does: not one a refresh, each of which builds the whole window again.
func m1PausedProgress(c *ui.Context, e ui.Element, key any, period time.Duration) float32 {
	now := c.Now()
	st := ui.Local(e, m1PausedClockKey{key}, func() m1PausedClock { return m1PausedClock{at: now} })
	ran := m1PausedRan(st, now, d1Active(c))
	if d1Active(c) {
		c.LoopFrame()
	}
	p := max(period, time.Millisecond)
	return float32(ran%p) / float32(p)
}

// m1PausedClockFor is the paused-capable loop's clock for a drawing that
// moves as the frames paint rather than as the view builds: ran(now) is
// how long it has run by now, and running whether it runs. The view moves
// the clock on as the window's focus changes (it builds again then); a
// Draw callback reads it, and asks for its next frame itself while it
// runs (ui.Painter.After), so only it paints again.
func m1PausedClockFor(c *ui.Context, e ui.Element, key any) (ran func(now time.Time) time.Duration, running bool) {
	now := c.Now()
	st := ui.Local(e, m1PausedClockKey{key}, func() m1PausedClock { return m1PausedClock{at: now} })
	running = d1Active(c)
	m1PausedRan(st, now, running)
	at, banked := st.at, st.ran
	return func(now time.Time) time.Duration {
		if at.IsZero() {
			return banked
		}
		return banked + max(now.Sub(at), 0)
	}, running
}

// m1PausedRan advances the clock to now, running or paused, and returns
// how long the animation has run.
func m1PausedRan(st *m1PausedClock, now time.Time, running bool) time.Duration {
	switch {
	case running && st.at.IsZero():
		st.at = now // resumed
	case !running && !st.at.IsZero():
		st.ran += now.Sub(st.at) // paused: bank the run
		st.at = time.Time{}
	}
	if st.at.IsZero() {
		return st.ran
	}
	return st.ran + now.Sub(st.at)
}
