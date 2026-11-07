package app

// The Mentions tutorial's list-inside markers: Chromium's disc marker is
// a 4px disc, not the font's smaller "•" glyph, and the marker's run
// ("• ") is 16.5 wide, up to the item's first run.

import "github.com/egoist/mygo/ui"

const (
	azMentionDiscRun = 16.5 // the marker's advance, disc and space
	azMentionDiscD   = 4    // the disc's diameter
	azMentionDiscX   = 0.5  // its left inset in the run
	azMentionDiscUp  = 1    // its bottom above the baseline
)

// azMentionDisc is the marker: an inline object, painted by
// azMentionDrawDisc on the paragraph.
func azMentionDisc(c *ui.Context) {
	ui.RichText(c, ui.Span{Text: "￼", ObjectWidth: azMentionDiscRun, ObjectHeight: azMentionDiscD + azMentionDiscUp})
}

// azMentionDrawDisc paints the item's marker (its first rune) in col.
func azMentionDrawDisc(el ui.Element, col ui.Color) ui.Element {
	return el.DrawObjects(func(pa *ui.Painter, at int, r ui.Rect) {
		if at != 0 {
			return
		}
		y := r.Y + r.H - azMentionDiscUp - azMentionDiscD
		pa.Fill(ui.Rect{X: r.X + azMentionDiscX, Y: y, W: azMentionDiscD, H: azMentionDiscD}, col, azMentionDiscD/2)
	})
}
