package editor

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
)

// Inline folds (State.InlineFolds), as CodeMirror's foldGutter shows a
// fold from a bracket: the lines up to the closing bracket's and the
// indent before it are hidden, and the line reads `{…}` and goes on with
// what follows the closing bracket. The … is .cm-foldPlaceholder's, with
// 1px of padding and 1px of margin each side.

// foldPlaceholder is the text of an inline fold.
const foldPlaceholder = "…"

// foldTail returns the offset of the bracket closing the inline fold f,
// on the line after the last f hides; none for an indentation fold.
func (ed *editor) foldTail(f fold) (int, bool) {
	if !ed.o.inlineFolds {
		return 0, false
	}
	r := &ed.view.text
	if f.end+1 >= r.LineCount() {
		return 0, false
	}
	open, ok := ed.trailingOpener(f.start, r.Line(f.start))
	if !ok {
		return 0, false
	}
	_, cl, ok := ed.matchBracket(r.LineStart(f.start) + open)
	if !ok || r.LineOf(cl) != f.end+1 {
		return 0, false
	}
	return cl, true
}

// inlineFoldW is the width of an inline fold's placeholder, its margins
// in.
func (ed *editor) inlineFoldW() float32 {
	v := &ed.view
	return v.shaped.get(foldPlaceholder, v.style).Width + 4
}

// paintInlineFold draws the placeholder after the last row of a folded
// line, and the closing bracket's line after it.
func (ed *editor) paintInlineFold(p *ui.Painter, line int, row *rowLayout, ox, y float32) {
	v := &ed.view
	ct := ed.theme
	x := ox + row.indent + row.width + 2
	ph := v.shaped.get(foldPlaceholder, v.style)
	n := len(foldPlaceholder)
	pc := rowLayout{pieces: []rowPiece{{to: n, l: ph, width: ph.Width}}, to: n}
	col := ct.FoldPlaceholder
	if col.A == 0 {
		col = ct.LineNumber
	}
	var cc runColors
	v.paintRow(p, &lineLayout{disp: foldPlaceholder}, &pc, x, y, &cc, func(int, ui.Color) ui.Color { return col })
	x += ph.Width + 2
	i := slices.IndexFunc(ed.folds, func(f fold) bool { return f.start == line })
	if i < 0 {
		return
	}
	cl, ok := ed.foldTail(ed.folds[i])
	if !ok {
		return
	}
	tl := v.line(v.text.LineOf(cl))
	d := tl.toDisp(cl-tl.start, false)
	tr := &tl.rows[tl.rowOf(d, false)]
	var tc runColors
	v.colorsOf(tl, &tc)
	v.paintRow(p, tl, tr, x-v.xOf(tl, tr, d), y, &tc, func(at int, c ui.Color) ui.Color {
		if at < d {
			return ui.Color{}
		}
		return c
	})
}

// paintSnippetFields draws the fields of the snippet being filled in on
// a row: SnippetField under the text of each, SnippetFieldPosition's
// dotted bar, 1.4px wide and 1.15em high from the text's top, at each
// empty one.
func (ed *editor) paintSnippetFields(p *ui.Painter, f *frame, l *lineLayout, row *rowLayout, ox, y float32) {
	ct := ed.theme
	if !ed.snippet.active() || ct.SnippetField.A == 0 && ct.SnippetFieldPosition.A == 0 {
		return
	}
	v := &ed.view
	end := l.start + len(l.text)
	h := v.ascent + v.descent
	top := y + (v.lineHeight-h)/2
	for _, fl := range ed.snippet.fields {
		for _, r := range fl {
			if r.End < l.start || r.Start > end {
				continue
			}
			a, b := l.toDisp(max(r.Start-l.start, 0), false), l.toDisp(min(r.End-l.start, len(l.text)), false)
			if r.Start < r.End {
				if ct.SnippetField.A > 0 {
					ed.fillRangeH(p, f, l, row, ox, top, h, a, b, ct.SnippetField, 0)
				}
				continue
			}
			if ct.SnippetFieldPosition.A == 0 || a < row.from || a > row.to {
				continue
			}
			// The bar's 1.4px, in whole device pixels as Chromium draws
			// borders, from 0.7px before the field (margin 0 -0.7px).
			sc := max(p.Scale(), 1)
			w := max(float32(math.Floor(1.4*float64(sc))), 1) / sc
			x := ox + v.xOf(l, row, a) - 0.7
			bh := v.font.Size * 1.15
			if bh <= 0 {
				bh = h
			}
			// Chromium's thin dotted border: dots as wide as the
			// border, a dot's width apart, the last clipped.
			for dy := float32(0); dy < bh; dy += 2 * w {
				p.Fill(ui.Rect{X: x, Y: top + dy, W: w, H: float32(math.Min(float64(w), float64(bh-dy)))}, ct.SnippetFieldPosition, 0)
			}
		}
	}
}
