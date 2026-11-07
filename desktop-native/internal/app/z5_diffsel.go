package app

// A selection in a long wrapped Edit diff survives scrolling. x1DiffWrapped
// builds only the rows near the viewport, and a text selection whose end
// row is unmounted is dropped; EditToolDiff keeps every row in the DOM, so
// a selection there stays, however far the diff scrolls, and copies every
// row it spans. Here the rows from the selection's first to its last stay
// built while it lasts.

import "github.com/egoist/mygo/ui"

type z5DiffSel struct {
	code string
	rows map[uint64]int // a row text's element id → its row
}

var z5DiffSels = map[*w6DiffState]*z5DiffSel{}

func z5DiffSelOf(st *w6DiffState) *z5DiffSel {
	s := z5DiffSels[st]
	if s == nil {
		if len(z5DiffSels) > 64 {
			clear(z5DiffSels)
		}
		s = &z5DiffSel{}
		z5DiffSels[st] = s
	}
	if s.rows == nil || s.code != st.code {
		s.code, s.rows = st.code, map[uint64]int{}
	}
	return s
}

// z5DiffSelRow notes the element of row i's text.
func z5DiffSelRow(st *w6DiffState, i int, t ui.Element) {
	z5DiffSelOf(st).rows[t.ID()] = i
}

// z5DiffSelRange widens the built rows first..last to the rows a selection
// in the diff's body spans (its ends are row texts this diff built).
func z5DiffSelRange(c *ui.Context, st *w6DiffState, first, last int) (int, int) {
	sel, ok := c.TextSelection()
	if !ok || len(sel.Parts) == 0 {
		return first, last
	}
	rows := z5DiffSelOf(st).rows
	for _, pt := range []ui.SelectedText{sel.Parts[0], sel.Parts[len(sel.Parts)-1]} {
		if i, ok := rows[pt.ID]; ok && i < len(st.lines) {
			first, last = min(first, i), max(last, i+1)
		}
	}
	return first, last
}
