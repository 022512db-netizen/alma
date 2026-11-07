package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// mrCtxPos places a ContextMenu's content as Radix does (side right,
// sideOffset 2, align start, collisionPadding 0) for a w×h panel at the
// pointer (px, py) in a ww×wh window. floating-ui's flip moves it to the
// pointer's left (side left) when the right overflows and the left
// overflows less; shift (main axis y) slides it up into the window near the
// bottom. dx is the enter's slide-in-from x: -slide on the right
// (slide-in-from-left-2), +slide once flipped (slide-in-from-right-2).
func mrCtxPos(ww, wh, px, py, w, h float32) (x, y, dx float32) {
	fx, fy := float32(math.Floor(float64(px))), float32(math.Floor(float64(py)))
	x, y, dx = fx+2, fy, -slide
	if over := x + w - ww; over > 0 {
		lx := fx - 2 - w
		if lover := -lx; lover < over {
			x, dx = lx, slide
		}
	}
	// Neither side fits: keep it in the window, as shift on the other
	// axis cannot (Radix would let it overflow; the window clips nothing).
	x = max(0, min(x, ww-w))
	if h > 0 && y+h > wh {
		y = max(0, wh-h)
	}
	return x, y, dx
}

// mrCtxPosC is mrCtxPos in c's window.
func mrCtxPosC(c *ui.Context, px, py, w, h float32) (x, y, dx float32) {
	ww, wh := c.Size()
	return mrCtxPos(ww, wh, px, py, w, h)
}
