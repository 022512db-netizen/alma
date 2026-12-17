package app

import (
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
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

// mrCtxPad is the vertical breathing room kept above and below a context menu
// when its height is clamped to the window.
const mrCtxPad = 8

// mrCtxMaxH returns the tallest a context menu may grow in c's window, leaving
// mrCtxPad above and below. Returns 0 when the window has no height yet so
// unmeasured frames are not collapsed.
func mrCtxMaxH(c *ui.Context) float32 {
	_, wh := c.Size()
	if wh <= 0 {
		return 0
	}
	return max(1, wh-2*mrCtxPad)
}

// mrCtxClampY keeps a menu of height h inside a window of height wh, centering
// it vertically when h hits mrCtxMaxH so the top and bottom keep mrCtxPad.
func mrCtxClampY(wh, y, h float32) float32 {
	if wh <= 0 || h <= 0 {
		return y
	}
	if y < 0 {
		y = 0
	}
	if y+h > wh {
		y = max(0, wh-h)
	}
	if maxH := max(float32(1), wh-2*mrCtxPad); h >= maxH-0.5 {
		y = max(0, (wh-h)/2)
	}
	return y
}

// ctxMenuPanel builds a scrollable menuPanel clamped to c's window height so
// long context menus stay reachable via wheel, trackpad, or scrollbar
// (Discord: Xylo).
func ctxMenuPanel(c *ui.Context, key string, p *theme.Palette, w float32) ui.Element {
	panel := menuPanel(ui.Scroll(c.Key(key)), p, w)
	if maxH := mrCtxMaxH(c); maxH > 0 {
		panel.MaxHeight(maxH).ScrollbarInsets(mrCtxPad, menuPanelBorder, mrCtxPad, 0)
	}
	return panel
}

// mrCtxPosC is mrCtxPos in c's window.
func mrCtxPosC(c *ui.Context, px, py, w, h float32) (x, y, dx float32) {
	ww, wh := c.Size()
	x, y, dx = mrCtxPos(ww, wh, px, py, w, h)
	y = mrCtxClampY(wh, y, h)
	if h <= 0 && wh > 0 {
		// Ensure a follow-up frame measures and repositions the menu even when
		// reduced motion skips the open animation.
		c.AnimationFrame()
	}
	return x, y, dx
}
