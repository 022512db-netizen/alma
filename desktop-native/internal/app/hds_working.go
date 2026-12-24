package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// hdsWorkingPeriod is one pass of the light through the matrix.
	hdsWorkingPeriod = 1600 * time.Millisecond
	// hdsWorkingFPS paces the dot wave on an even divisor of the display's
	// refresh rate via CADisplayLink/vblank rather than an unsynced 25 fps Go
	// timer (which beats against 60/120 Hz refreshes and quantizes frames).
	// It is the endless animations' rate: the dots only fade, the brightest
	// step a tenth of the way at 30 a second, while the fastest drawing sets
	// the pace of all that moves in the window, so at 60 an agent at work
	// had the shimmer, spinners and clocks drawn 60 times a second too
	// (postmortem 429). Background windows drop to d1ClockInactiveFPS (10 fps).
	hdsWorkingFPS           = d1LoopFPS
	hdsWorkingFPSBackground = d1ClockInactiveFPS
	// hdsWorkingStillPhase holds the band on the middle diagonal under
	// Reduce Motion, matching iOS and Android AgentWorkingIndicator.
	hdsWorkingStillPhase = 2.0 / 7
)

// hdsWorking is an agent at work: a 3×3 matrix of fine dots with a soft
// band of light drifting through it on the diagonal, top-left to
// bottom-right, over and over. It only fades (no turning, no travel), so it
// stays quiet in a list where many agents work at once, and every instance
// shares the animation clock origin (p3_animclock.go), so a column of
// working rows breathes in step. It repaints in repaintParts without
// building the view.
func hdsWorking(c *ui.Context, col ui.Color, size float32) ui.Element {
	still := c.Preferences().ReduceMotion
	fps := float32(hdsWorkingFPS)
	if !d1Active(c) {
		fps = hdsWorkingFPSBackground
	}
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		if still {
			hdsWorkingPaint(pt, r, col, hdsWorkingStillPhase)
			return
		}
		n := p3ClockSince(pt.Now())
		ph := float32(n%int64(hdsWorkingPeriod)) / float32(hdsWorkingPeriod)
		hdsWorkingPaint(pt, r, col, ph)
		pt.AnimationFrameRate(fps)
	})
}

// hdsWorkingLevels is each dot's light (0–1) at phase ph (0–1): a
// Gaussian band whose centre goes round a loop of hdsWorkingSpan
// diagonals, five of them the matrix's and the rest a rest beyond its
// corner, so the light leaves at the bottom right as it comes back in at
// the top left with no jump.
func hdsWorkingLevels(ph float32) (lv [9]float32) {
	const span, sigma = 7.0, 0.95
	x := float64(ph) * span
	for i := range lv {
		k := float64(i/3 + i%3) // its diagonal, 0–4
		d := math.Mod(k-x+span*1.5, span) - span/2
		lv[i] = float32(math.Exp(-d * d / (2 * sigma * sigma)))
	}
	return lv
}

func hdsWorkingPaint(pt *ui.Painter, r ui.Rect, col ui.Color, ph float32) {
	// Dots of a sixth of the box on a pitch of three eighths: 2pt on 4.5pt
	// in the sidebar's 12pt slot. Keep dot diameter constant so Painter.Fill's
	// pixel-edge snapping never pops individual dots asymmetrically by ±1px.
	dot := r.W / 6
	pitch := r.W * 3 / 8
	x0 := r.X + (r.W-2*pitch-dot)/2
	y0 := r.Y + (r.H-2*pitch-dot)/2
	for i, v := range hdsWorkingLevels(ph) {
		x := x0 + float32(i%3)*pitch
		y := y0 + float32(i/3)*pitch
		pt.Fill(ui.Rect{X: x, Y: y, W: dot, H: dot}, col.Alpha(.2+.8*v), dot/2)
	}
}
