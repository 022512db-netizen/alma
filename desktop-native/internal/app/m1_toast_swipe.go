package app

// Toast swipe-to-dismiss (m1): sonner 2.0.7's pointer handlers on a toast,
// for the Toaster Electron mounts (position="top-center", so the default
// swipe directions are ["top", "center"]: up follows the pointer, down is
// damped, sideways does nothing).
//
//   - pointerdown (not the right button, not on a button, not a loading
//     toast) starts the swipe and its clock;
//   - the first move past 1px locks the axis; on that axis a move the
//     directions allow follows the pointer, the other way it is damped by
//     1/(1.5+|d|/20); the toast follows with no transition;
//   - pointerup: |amount| >= 45 (SWIPE_THRESHOLD) or |amount|/ms > 0.11
//     dismisses it: swipe-out-up/down, 200ms ease-out from
//     translateY(amount) to translateY(amount ∓ 100%), opacity 1 → 0, then
//     unmounted (TIME_BEFORE_UNMOUNT, toaster's 200ms). Below that the
//     amount goes back to 0 over the toast's transform transition (.4s
//     ease).

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	m1SwipeThreshold = 45
	m1SwipeVelocity  = 0.11 // px per ms
	m1SwipeOutDur    = 200 * time.Millisecond
)

var m1SwipeOutEase = ui.CubicBezier(0, 0, .58, 1)

type m1Swipe struct {
	down       bool
	at         time.Time // dragStartTime
	dx, dy     float32   // the pointer's travel since pointerdown
	axis       byte      // 0 until locked, then 'x' or 'y'
	amount     float32   // --swipe-amount-y (x never moves at top-center)
	out        bool      // data-swipe-out
	outAt      time.Time // when the swipe-out began
	outDir     float32   // -1 up, +1 down
	baseY, opa float32   // the toast's --y and opacity when it swiped out
}

type m1SwipeKey struct{}
type m1SwipeBackKey struct{}

// m1SwipeDamp is sonner's getDampening applied to d.
func m1SwipeDamp(d float32) float32 {
	if d < 0 {
		return d / (1.5 - d/20)
	}
	return d / (1.5 + d/20)
}

// m1SwipeAmount is the vertical swipe amount for the pointer's travel dy,
// at top-center: up as is, down damped.
func m1SwipeAmount(dy float32) float32 {
	if dy < 0 {
		return dy
	}
	if dd := m1SwipeDamp(dy); dd < dy {
		return dd
	}
	return dy
}

// m1SwipeDismisses is onPointerUp's test.
func m1SwipeDismisses(amount float32, taken time.Duration) bool {
	a := amount
	if a < 0 {
		a = -a
	}
	ms := float32(taken) / float32(time.Millisecond)
	return a >= m1SwipeThreshold || (ms > 0 && a/ms > m1SwipeVelocity)
}

// m1ToastSwipeHold keeps a toast that swiped out where it was: its
// data-removed rules do not apply under data-swipe-out, the swipe-out
// keyframes move it instead. y and op are the toaster's targets.
func m1ToastSwipeHold(t ui.Element, y, op float32) (float32, float32) {
	st := ui.Local(t, m1SwipeKey{}, func() *m1Swipe { return &m1Swipe{} })
	if (*st).out {
		return (*st).baseY, (*st).opa
	}
	return y, op
}

// m1ToastSwipe runs the swipe on toast t (it, own tall) and returns its
// translateY and opacity: y and op, the toaster's animated ones, with the
// swipe composed on them.
func m1ToastSwipe(c *ui.Context, t ui.Element, it *toastItem, own, y, op float32) (float32, float32) {
	st := *ui.Local(t, m1SwipeKey{}, func() *m1Swipe { return &m1Swipe{} })
	now := c.Now()
	if st.out {
		if c.Preferences().ReduceMotion {
			return y + st.amount, op
		}
		k := float32(1)
		if el := now.Sub(st.outAt); el < m1SwipeOutDur {
			k = m1SwipeOutEase(float32(el) / float32(m1SwipeOutDur))
			c.AnimationFrame()
		}
		return y + st.amount + st.outDir*own*k, op * (1 - k)
	}
	if !it.removed.IsZero() || it.kind == f2ToastLoading {
		st.down = false
		return y, op
	}
	dx, dy, pressed := t.Dragged()
	if pressed {
		if !st.down {
			*st = m1Swipe{down: true, at: now}
		}
		st.dx += dx
		st.dy += dy
		if st.axis == 0 {
			if ax, ay := m1Abs(st.dx), m1Abs(st.dy); ax > 1 || ay > 1 {
				st.axis = 'y'
				if ax > ay {
					st.axis = 'x'
				}
			}
		} else if st.axis == 'y' {
			st.amount = m1SwipeAmount(st.dy)
		}
		t.Jump(m1SwipeBackKey{}, st.amount)
		return y + st.amount, op
	}
	if st.down {
		st.down = false
		amount := float32(0)
		if st.axis == 'y' {
			amount = st.amount
		}
		if m1SwipeDismisses(amount, now.Sub(st.at)) {
			st.out, st.outAt, st.baseY, st.opa = true, now, y, op
			st.outDir = -1
			if amount > 0 {
				st.outDir = 1
			}
			it.removed = now
			c.AnimationFrame()
			return y + st.amount, op
		}
		st.amount = 0
	}
	back := t.AnimateWith(m1SwipeBackKey{}, 0, toastMove, cssEase)
	return y + back, op
}

func m1Abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
