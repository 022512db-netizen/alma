package app

import "math"

// hdtGridMax is the most cells a side the view asks a pane for.
const hdtGridMax = 1000

// hdtGrid is the terminal grid a herdr screen view holds whole: viewport
// is the text's width (the box's, less hdtViewInset and the bar's gutter),
// height the box's. Columns are what the width takes at the user's font
// size; rows what fits under the padding at the row pitch the view will
// draw them at, which in fit mode is the size that fills the width with
// those columns (as hdtScreen works it out once the pane has them). The
// pane is sized to it, so a full-screen program's last row (Claude Code's
// input box and status line) is on screen with no scrolling. 0, 0 when
// the box isn't laid out yet or has no room for a terminal.
func hdtGrid(viewport, height, fontSize, cell, dpr float32, fit bool) (cols, rows int) {
	if viewport <= 0 || height <= 0 || fontSize <= 0 || cell <= 0 {
		return 0, 0
	}
	// A hair of slack: a width or height that is exactly n cells is n.
	const slack = 1e-3
	cols = int(math.Floor(float64(viewport/(fontSize*cell)) + slack))
	if cols < 2 {
		return 0, 0
	}
	size := fontSize
	if fit {
		size = hdtClamp(viewport/(float32(cols)*cell), hdtFitMin, hdtSizeMax)
	}
	rows = int(math.Floor(float64((height-hdtPadTop-hdtPadBottom)/ga1RowPitch(size, dpr)) + slack))
	if rows < 2 {
		return 0, 0
	}
	return min(cols, hdtGridMax), min(rows, hdtGridMax)
}
