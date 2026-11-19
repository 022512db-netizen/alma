package app

// fa3_share_fling.go: the Share preview's drag inertia, react-zoom-pan-
// pinch 3.7.0's handleVelocityPanning. Velocity is the last move's
// distance (over min(1, wrapper/window width); the preview fills most of
// the window, so taken as 1) and its speed, px/ms. A release with speed > 0.1 while the content is bigger
// than the wrapper (scale > 1) glides for max(400·speed, 400) ms on the
// library's easeOut: every frame adds velocity·(1 − step) to the pan,
// limited to the bounds; a release past the bounds is pulled back to them
// over 400 ms (velocityAlignmentTime) instead.

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	fa3FlingMinSpeed = 0.1
	fa3FlingTime     = 400 // velocityAnimation.animationTime, ms
	fa3FlingAlign    = 400 // alignmentAnimation.velocityAlignmentTime, ms
	fa3FlingFrame    = 1000.0 / 60
)

type fa3Fling struct {
	vx, vy, speed float32
	moved         time.Duration // the last move (fa3FlingNow); 0 = none
	on            bool
	start, last   time.Duration
	dur           float32 // ms
	sx, sy        float32 // the pan at release
}

const fa3FlingClock = time.Hour

// fa3FlingNow is the frame's time on the wrapper's clock (a Loop, read
// only while a drag or a glide runs, so it keeps no frames coming
// otherwise), so that a test's clock drives it too.
func fa3FlingNow(box ui.Element) time.Duration {
	return time.Duration(float64(box.Loop(fa3FlingKey{}, fa3FlingClock, ui.Linear))*float64(fa3FlingClock)) + time.Millisecond
}

type fa3FlingKey struct{}

func fa3Since(now, then time.Duration) float32 {
	d := now - then
	if d < 0 {
		d += fa3FlingClock
	}
	return float32(d) / float32(time.Millisecond)
}

var fa3Flings sync.Map // *qwShare → *fa3Fling

func (s *qwShare) fa3Fl() *fa3Fling {
	v, _ := fa3Flings.LoadOrStore(s, &fa3Fling{})
	return v.(*fa3Fling)
}

// fa3FlingMove is handleCalculateVelocity for a drag step (dx, dy); any
// press stops a glide.
func (s *qwShare) fa3FlingMove(box ui.Element, dx, dy float32) {
	f := s.fa3Fl()
	f.on = false
	if dx == 0 && dy == 0 {
		return
	}
	now := fa3FlingNow(box)
	if f.moved != 0 {
		ms := max(fa3Since(now, f.moved), 1)
		f.vx, f.vy = dx, dy
		f.speed = float32(math.Hypot(float64(dx), float64(dy))) / ms
	}
	f.moved = now
}

// fa3FlingRelease is handlePanningEnd: true when it glides (and the pan
// is left where the drag put it).
func (s *qwShare) fa3FlingRelease(box ui.Element) bool {
	f := s.fa3Fl()
	f.moved = 0
	if f.speed <= fa3FlingMinSpeed || s.zoom <= 1 {
		f.speed = 0
		return false
	}
	now := fa3FlingNow(box)
	f.on, f.start, f.last = true, now, now
	f.dur = max(fa3FlingTime*f.speed, fa3FlingAlign)
	f.sx, f.sy = s.panX, s.panY
	f.speed = 0
	return true
}

// fa3FlingStep moves a glide on a frame; true while it goes on.
func (s *qwShare) fa3FlingStep(box ui.Element) bool {
	f := s.fa3Fl()
	if !f.on {
		return false
	}
	now := fa3FlingNow(box)
	el := fa3Since(now, f.start)
	if el >= f.dur {
		f.on = false
		return false
	}
	// The library steps once per animation frame; scale to 60 Hz.
	k := fa3Since(now, f.last) / fa3FlingFrame
	f.last = now
	step := szShareEase(el / f.dur)
	align := 1 - szShareEase(min(1, el/fa3FlingAlign))
	lx, hx, ly, hy := s.szPanRange(s.zoom) // sz_share.go
	s.panX = fa3FlingPos(s.panX+f.vx*(1-step)*k, f.sx, s.panX, lx, hx, s.sz.bw, align)
	s.panY = fa3FlingPos(s.panY+f.vy*(1-step)*k, f.sy, s.panY, ly, hy, s.sz.bh, align)
	s.sz.dur, s.sz.jump = 0, true
	return true
}

// fa3FlingPos is getVelocityPosition with limitToBounds; the padding is
// sizeX/Y 100%, the wrapper's whole size.
func fa3FlingPos(next, start, cur, lo, hi, pad, step float32) float32 {
	if start > hi && cur > hi {
		return szClamp32(hi+(next-hi)*step, hi, hi+pad)
	}
	if start < lo && cur < lo {
		return szClamp32(lo+(next-lo)*step, lo-pad, lo)
	}
	return szClamp32(next, lo, hi)
}
