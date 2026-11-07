package ui

import (
	"math"
)

// cssPixelText tells that text baselines and box edges snap to whole
// layout pixels before device pixels, as Chromium paints a page whose
// device scale factor is emulated (DevTools' device mode, Playwright's
// deviceScaleFactor, on every OS): it lays the page out at the screen's
// own scale, in CSS pixels, and only rasters it larger. The top of each
// text box is then rounded to a whole CSS pixel ("to ensure consistent
// line heights", TextFragmentPainter) before the font's ascent, rounded
// to whole pixels by SimpleFontData, is added, and the rectangles of
// backgrounds, borders, shadows, clips, images and SVG roots are pixel
// snapped (PixelSnappedIntRect) in CSS pixels: at 2x, a box at y 7.625
// 22.75 high paints device rows 16..60, not 15..61.
//
// A real scale factor does not do this, on macOS as elsewhere: Chromium
// zooms the page by it (zoom for DSF, on every platform since 2022), lays
// it out in device pixels and snaps to them, as MyGo does by default.
// Measured in Chromium 151 and Electron 38 at a forced scale factor of 2,
// on macOS, Windows and Linux. The mode is for comparing with screenshots
// of such emulated pages (SetCSSPixelSnap).
var cssPixelText bool

// SetCSSPixelSnap sets whether windows paint text baselines and box edges
// snapped to whole layout pixels before device pixels where the scale is
// not 1, as Chromium paints a page whose device scale factor is emulated,
// as Playwright's deviceScaleFactor screenshots are, rather than as a
// browser window on a high-density screen (the default). For tests that
// compare with such screenshots; set it before the first frame.
func SetCSSPixelSnap(on bool) { cssPixelText = on }

// textSnap returns how far to move a baseline at y DIPs so that it lands
// as Chromium's text does (cssPixelText), 0 where text snaps to device
// pixels only. The rounding is in the content space of the innermost
// scroll container and of the layer painting (snapY), so that text does
// not jitter against its boxes as they scroll, nor jump as a fading
// group's layer gives way to painting in place.
//
// The line layout puts baselines a whole number of DIPs below the top of
// the text box (the rounded ascent and floored half leading of cssBox), so
// rounding the baseline is rounding the box's top.
func (p *Painter) textSnap(y float32) float32 {
	if !cssPixelText || p.scale == 1 {
		return 0
	}
	z := p.rt.zoomFactor()
	return layoutRound((y+p.snapY)*z)/z - p.snapY - y
}

// layoutRound rounds v CSS pixels as Chromium's LayoutUnit::Round does: to
// LayoutUnits (1/64 px) first, so that a box at 45.5 DIPs a float's
// rounding error short of it rounds as Chromium's 45.5 does, then halves
// up.
func layoutRound(v float32) float32 {
	lu := math.Round(float64(v)*64) / 64
	return float32(math.Floor(lu + 0.5))
}

// boxSnap returns r, an element's box or one of its parts in DIPs, with its
// edges at whole layout pixels where Chromium would pixel snap it
// (cssPixelText): x and y rounded, and the far edges too, so that the size
// is round(x+w)-round(x) as SnapSizeToPixel's. The rounding is in the
// same space as textSnap's: the content of the innermost scroll container
// and of the layer painting, where its text rounds. r as it is otherwise:
// snap then rounds its edges to device pixels.
func (p *Painter) boxSnap(r Rect) Rect {
	if !cssPixelText || p.scale == 1 {
		return r
	}
	z := p.rt.zoomFactor()
	x0, x1 := layoutRound((r.X+p.snapX)*z), layoutRound((r.X+r.W+p.snapX)*z)
	y0, y1 := layoutRound((r.Y+p.snapY)*z), layoutRound((r.Y+r.H+p.snapY)*z)
	return Rect{x0/z - p.snapX, y0/z - p.snapY, (x1 - x0) / z, (y1 - y0) / z}
}

// boxBorders returns the widths of an element's border in device pixels:
// as borders does, but for cssPixelText, where Chromium has border widths
// in whole CSS pixels, at least one wide (a 0.5px border paints two device
// pixels at 2x, a 1.5px one two).
func (p *Painter) boxBorders(w [4]float32) [4]float32 {
	if !cssPixelText || p.scale == 1 {
		return p.borders(w)
	}
	z := p.rt.zoomFactor()
	for i, v := range w {
		if v > 0 {
			w[i] = round(max(float32(math.Floor(float64(v*z+1.0/128))), 1) / z * p.scale)
		}
	}
	return w
}

// Scrolled paints what paint draws as content scrolled by dx and dy DIPs,
// as a scroll container's, which an element drawing its own scrolling
// content (Draw) does: its text and boxes then snap where the content
// lays them out, as in a scroll container, not where the window shows
// them (SetCSSPixelSnap), so that they do not jitter against each other
// as the content scrolls.
func (p *Painter) Scrolled(dx, dy float32, paint func()) {
	sx, sy := p.snapX, p.snapY
	p.snapX, p.snapY = sx+dx, sy+dy
	defer func() { p.snapX, p.snapY = sx, sy }()
	paint()
}

// SnapLifted tells that the element is where a CSS translate of -dy DIPs
// moves it from dy lower, as a dialog centered by translate(-50%, -50%):
// Chromium rounds the text and boxes of such an element to whole pixels
// where it is laid out, before the translation moves it, so that they
// land on device pixels as there, not as at its place (SetCSSPixelSnap).
func (e *node) SnapLifted(dy float32) *node {
	e.snapLift = dy
	return e
}
