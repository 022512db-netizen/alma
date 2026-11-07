package app

import "github.com/egoist/mygo/ui"

// Annotate (gw_annotate.go) refinements of the 1:1 pass.

// lzAnnoRect is drawRegion's strokeRect under lineJoin 'round': the
// stroke centred on the box's edge, its outer corners rounded by half
// its width, its inner ones sharp. (Painter.Stroke strokes inside the
// edge, square.)
func lzAnnoRect(pt *ui.Painter, r ui.Rect, col ui.Color, sw float32) {
	var path ui.Path
	path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(r.X, r.Y+r.H).Close()
	pt.StrokePath(&path, sw, col)
}

// lzAnnoBadgeDY is how far below the badge's centre its digit sits:
// fillText at cy + badgeR*0.05 with textBaseline 'middle', r the badge's
// radius on screen.
func lzAnnoBadgeDY(r float32) float32 { return r * 0.05 }

// lzAnnoChip caps a region's chip at maxWidth max(140, 60% of the canvas),
// as Electron's absolutely placed wrapper does; it is as wide as its
// content otherwise.
func lzAnnoChip(chip ui.Element, dw float32) {
	chip.MaxWidth(max(140, dw*0.6))
}

// lzAnnoInputMax is the chip input's max-w-[40vw].
func lzAnnoInputMax(c *ui.Context) float32 {
	w, _ := c.Size()
	return w * 0.4
}
