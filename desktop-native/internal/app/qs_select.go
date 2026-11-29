package app

// Quote on select (Discord: soulz): what the chat's selection pill
// (messages_chrome_select.go) and the file preview's quote popup
// (tk_quote.go) share. A triple click takes the line it lands on, a code
// block's line or a prose paragraph, rather than one wrapped row; a double
// click keeps the word, as everywhere else on the platform (X: @qsx08148863).
// Either pill grows in from where the selection was let go.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var qsEaseOut = ui.CubicBezier(.23, 1, .32, 1)

const qsPopIn = 160 * time.Millisecond

// qsLineEdges is the hard line of text that rune at falls in: from the
// rune after the last newline before it to the next newline. A paragraph
// with no newline is one line, whole.
func qsLineEdges(text string, at int) (int, int) {
	r := []rune(text)
	at = min(max(at, 0), len(r))
	a, b := at, at
	for a > 0 && r[a-1] != '\n' {
		a--
	}
	for b < len(r) && r[b] != '\n' {
		b++
	}
	// the line's own indentation and trailing blanks are not the line
	for a < b && (r[a] == ' ' || r[a] == '\t') {
		a++
	}
	for b > a && (r[b-1] == ' ' || r[b-1] == '\t' || r[b-1] == '\r') {
		b--
	}
	return a, b
}

// qsExpandClick turns a let-go triple click's selection, a wrapped row,
// into the hard line it is in. A double click's word stays a word. It
// reports whether it changed the selection; the new one is read next frame.
func qsExpandClick(c *ui.Context, sel ui.TextSelection) bool {
	if sel.Unit < 3 || sel.Dragging || len(sel.Parts) != 1 {
		return false
	}
	p := sel.Parts[0]
	a, b := qsLineEdges(p.Text, p.Start)
	if b <= a || a == p.Start && b == p.End {
		return false
	}
	if p.End > b || p.Start < a { // a drag by words across lines stays as it is
		return false
	}
	return c.SelectText(p.ID, a, p.ID, b)
}

// qsGrowIn is the pills' entrance: from 95% and transparent to whole, with
// a strong ease-out, grown from the corner nearest the selection (ox, oy
// in 0..1 of the pill). Reduce Motion keeps the fade. measured is whether
// the pill has a size yet; until it has, it stays hidden.
func qsGrowIn(c *ui.Context, e ui.Element, entered *bool, ox, oy float32, measured bool) {
	if !*entered {
		*entered = true
		e.Jump("in", 0)
	}
	in := e.AnimateWith("in", 1, qsPopIn, qsEaseOut)
	if !c.Preferences().ReduceMotion {
		e.TransformOrigin(ox, oy).Scale(.95+.05*in, .95+.05*in)
	}
	if measured {
		e.Opacity(in)
	} else {
		e.Opacity(0)
		c.Invalidate()
	}
}
