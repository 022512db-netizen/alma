package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// m2SnapOrigin moves r's origin down to whole device pixels: Chromium
// paints the diagram's <svg> from a whole-pixel origin. Floor fits most of
// the references (classic, er, labels, hyper, tree, skip, state, xy); an
// origin with a small fraction (fan, long, seq) is painted one pixel right
// of it there, a rule not found yet (wt/m2-out/tools/m2lines.py).
func m2SnapOrigin(p *ui.Painter, r ui.Rect) ui.Rect {
	s := p.Scale()
	if s <= 0 {
		return r
	}
	r.X = float32(math.Floor(float64(r.X*s)+0.01)) / s
	r.Y = float32(math.Floor(float64(r.Y*s)+0.01)) / s
	return r
}
