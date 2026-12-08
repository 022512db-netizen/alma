package app

import (
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Hold Cmd+Q to quit, after T3Code's QuitHold: one press only says how
// to quit, so a slip of the finger beside Cmd+W or Cmd+A never closes a
// running agent. Holding the keys, or pressing them twice, quits. Once a
// hold has quit, the windows go clear at once, and the quit itself waits
// until the key repeats stop, so a trailing repeat can't reach the app
// that comes to the front next. The Quit menu item and the Dock's Quit
// quit at once. Settings → General → Window Behavior turns it off.
// A hold is also read from the keys' state once qhHoldFor has passed, so it
// quits where no key repeat comes (Key Repeat off; X: @gpt666666).

const (
	qhHoldFor  = 1200 * time.Millisecond // a hold this long quits
	qhTwice    = 500 * time.Millisecond  // a second press this soon quits
	qhGrace    = 600 * time.Millisecond  // quiet after the last repeat before the quit
	qhLinger   = 1200 * time.Millisecond // the hint stays this long after the last key
	qhPref     = "app.confirmQuit"
	qhRestored = 8 * time.Second // a quit a willQuit hook cancelled shows the windows again
)

type qhAction uint8

const (
	qhHoldBack  qhAction = iota // show the hint
	qhQuit                      // quit now
	qhQuitQuiet                 // conceal; quit once the repeats stop
)

type quitHold struct {
	mu         sync.Mutex
	last       time.Time // the last fresh press
	heldSince  time.Time
	lastKey    time.Time // the last press or repeat
	lastRepeat time.Time
	cadence    time.Duration
	quitting   bool
	timer      *time.Timer
	holdTimer  *time.Timer

	loaded, off bool
}

// press decides a Cmd+Q from the keyboard.
func (q *quitHold) press(repeat bool, now time.Time) qhAction {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.lastKey = now
	if repeat {
		from := q.lastRepeat
		if from.IsZero() {
			from = q.heldSince
		}
		if !from.IsZero() {
			q.cadence = now.Sub(from)
		}
		q.lastRepeat = now
		if q.quitting {
			return qhQuitQuiet
		}
		if !q.heldSince.IsZero() && now.Sub(q.heldSince) >= qhHoldFor {
			q.quitting = true
			return qhQuitQuiet
		}
		return qhHoldBack
	}
	if q.quitting {
		return qhQuitQuiet
	}
	prev := q.last
	q.last, q.heldSince, q.lastRepeat = now, now, time.Time{}
	if !prev.IsZero() && now.Sub(prev) <= qhTwice {
		q.last = time.Time{}
		return qhQuit
	}
	return qhHoldBack
}

// quiet is how long the quit waits after the last repeat: longer than two
// repeats at a slow key-repeat rate.
func (q *quitHold) quiet() time.Duration {
	q.mu.Lock()
	defer q.mu.Unlock()
	return max(qhGrace, 2*q.cadence)
}

// hint reports whether the hint shows at now, and for how much longer.
func (q *quitHold) hint(now time.Time) (bool, time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.quitting || q.lastKey.IsZero() {
		return false, 0
	}
	left := qhLinger - now.Sub(q.lastKey)
	return left > 0, left
}

// held decides a press still held qhHoldFor after it began, read from the
// key state rather than from repeats (which a Key Repeat setting of Off, or
// a long Delay Until Repeat, never sends): when this is still the hold that
// began at since, it quits as a hold does.
func (q *quitHold) held(since time.Time, down bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !down || q.quitting || !q.heldSince.Equal(since) {
		return false
	}
	q.quitting = true
	return true
}

// armHold (re)starts the hold check of the press that began at since.
func (q *quitHold) armHold(since time.Time, fn func(since time.Time)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.holdTimer != nil {
		q.holdTimer.Stop()
	}
	q.holdTimer = time.AfterFunc(qhHoldFor, func() { fn(since) })
}

func (q *quitHold) reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.timer != nil {
		q.timer.Stop()
	}
	if q.holdTimer != nil {
		q.holdTimer.Stop()
		q.holdTimer = nil
	}
	q.quitting, q.last, q.heldSince, q.lastRepeat, q.lastKey, q.timer = false, time.Time{}, time.Time{}, time.Time{}, time.Time{}, nil
}

// quitAfter (re)starts the quiet timer.
func (q *quitHold) quitAfter(d time.Duration, fn func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.timer != nil {
		q.timer.Stop()
	}
	q.timer = time.AfterFunc(d, fn)
}

func (a *App) qhOn() bool {
	q := &a.qh
	if !q.loaded {
		q.loaded = true
		var on bool
		if artPrefGet(qhPref, &on) {
			q.off = !on
		}
	}
	return !q.off
}

func (a *App) qhSet(on bool) {
	a.qh.loaded, a.qh.off = true, !on
	artPrefSet(qhPref, on)
}

// qhInstall has Cmd+Q go through the hold (SetupSystem, macOS).
func (a *App) qhInstall() {
	if runtime.GOOS != "darwin" {
		return
	}
	q := &a.qh
	quit := func() {
		mygo.App.Quit()
		// A willQuit hook may keep the app running.
		time.AfterFunc(qhRestored, func() {
			q.reset()
			for _, w := range mygo.Windows() {
				w.SetOpacity(1)
			}
		})
	}
	conceal := func() {
		for _, w := range mygo.Windows() {
			w.SetOpacity(0)
		}
	}
	mygo.App.SetQuitShortcut(func(repeat bool) bool {
		if !a.qhOn() {
			return true
		}
		now := time.Now()
		switch q.press(repeat, now) {
		case qhQuit:
			return true
		case qhQuitQuiet:
			conceal()
			q.quitAfter(q.quiet(), quit)
		case qhHoldBack:
			if !repeat {
				// Still held when the hold is up: quit once the keys
				// are let go, so their key-up can't reach the app that
				// comes to the front next.
				key := qhPressedKey()
				q.armHold(now, func(since time.Time) {
					if !q.held(since, qhHeld(key)) {
						return
					}
					mygo.RunOnMain(conceal)
					deadline := time.Now().Add(qhRestored)
					var released func()
					released = func() {
						if qhHeld(key) && time.Now().Before(deadline) {
							q.quitAfter(50*time.Millisecond, released)
							return
						}
						q.quitAfter(q.quiet(), quit)
					}
					released()
				})
			}
		}
		a.update(func() {})
		return false
	})
}

// qhHint is the hint over the window while a press is held back.
func (a *App) qhHint(c *ui.Context, p *theme.Palette) {
	show, left := a.qh.hint(c.Now())
	if !show {
		return
	}
	c.After(left)
	msg := i18n.T("settings.window.quitHoldHint", "Hold ⌘Q or press it twice to quit")
	ui.Column(c.Key("quit-hold")).Absolute().Left(0).Right(0).Top(0).Bottom(0).AlignItems(ui.Center).PassThrough().Children(func() {
		ui.Box(c).Grow(22) // top-[22%]
		ui.Box(c).Shrink(0).Radius(999).Background(p.Foreground.Alpha(0.95)).Padding(13, 26).
			Shadow(0, 20, 25, -5, ui.RGBA(0, 0, 0, 0.2)).Label(msg).Children(func() {
			ui.Text(c, msg).FontSize(19.5).FontWeight(700).LineHeight(1.33).TextColor(p.Background)
		})
		ui.Box(c).Grow(78)
	})
}
