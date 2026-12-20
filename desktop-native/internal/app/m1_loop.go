package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// m1PausedClock is a CSS infinite animation's run time under
// animation-play-state: paused while the window is in the background
// (.alma-window-inactive): it counts only the time it ran, so the
// animation holds its frame behind another app and on focus goes on from
// that frame, as Chrome's does. ran is what it ran before at, the moment
// it last resumed, zero while it is paused.
type m1PausedClock struct {
	ran time.Duration
	at  time.Time
}

type m1PausedClockKey struct{ k any }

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
