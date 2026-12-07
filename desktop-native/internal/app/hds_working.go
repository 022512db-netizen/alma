package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// hdsWorking is an agent at work: a 3×3 matrix of fine dots with a soft
// band of light drifting through it on the diagonal, top-left to
// bottom-right, over and over. It only fades (no turning, no travel), so it
// stays quiet in a list where many agents work at once, and every instance
// shares the animation clock (p3_animclock.go), so a column of working rows
// breathes in step. It repaints without building the view.
func hdsWorking(c *ui.Context, col ui.Color, size float32) ui.Element {
	tick := d1ClockTickOf(c) // d1_ambient.go: 10 fps behind another app
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		n := p3ClockSince(pt.Now())
		pt.After(time.Duration(int64(tick) - n%int64(tick)))
		at := n - n%int64(tick)
		hdsWorkingPaint(pt, r, col, float32(at%int64(hdsWorkingPeriod))/float32(hdsWorkingPeriod))
	})
}

// hdsWorkingPeriod is one pass of the light through the matrix.
const hdsWorkingPeriod = 1600 * time.Millisecond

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
	// in the sidebar's 12pt slot.
	dot := r.W / 6
	pitch := r.W * 3 / 8
	x0 := r.X + (r.W-2*pitch-dot)/2
	y0 := r.Y + (r.H-2*pitch-dot)/2
	for i, v := range hdsWorkingLevels(ph) {
		d := dot * (1 + .2*v)
		cx := x0 + float32(i%3)*pitch + dot/2
		cy := y0 + float32(i/3)*pitch + dot/2
		pt.Fill(ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}, col.Alpha(.2+.8*v), d/2)
	}
}
