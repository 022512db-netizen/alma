package app

import "github.com/egoist/mygo/ui"

// x2CapBoxes are collectRedactionCandidates' elements in the order that
// keeps its outermost-block rule: Markdown's content blocks (blockquote,
// pre, li, td, marked with ui.MarkBlock) first, outer before inner, then
// images and the remaining text boxes (p, h*, textarea). gwcCandidates
// drops a box inside one it already took, so a quote, a code block, a
// list item or a table cell is one candidate rather than one per line or
// paragraph, as a page's querySelectorAll in document order gives. Text in
// a header cell (th, which the selector leaves out) is dropped, and so is
// a labelled box that holds a block (a code block's frame with its header,
// a div the selector never picks).
func x2CapBoxes(c *ui.Context) []ui.Rect {
	blocks, skips := c.BlockBoxes()
	out := append(blocks, c.ImageBoxes()...)
	for _, r := range c.TextBoxes() {
		if !x2CapInAny(r, skips) && !x2CapHoldsAny(r, blocks) {
			out = append(out, r)
		}
	}
	return out
}

func x2CapInAny(r ui.Rect, in []ui.Rect) bool {
	for _, o := range in {
		if r.X >= o.X-0.5 && r.Y >= o.Y-0.5 && r.X+r.W <= o.X+o.W+0.5 && r.Y+r.H <= o.Y+o.H+0.5 {
			return true
		}
	}
	return false
}

func x2CapHoldsAny(r ui.Rect, blocks []ui.Rect) bool {
	for _, b := range blocks {
		if x2CapInAny(b, []ui.Rect{r}) {
			return true
		}
	}
	return false
}
