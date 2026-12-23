package ui

import "github.com/egoist/mygo/internal/text"

// TextBox draws a box behind runes Start up to End of a text input's
// text, in the frames that call TextBoxes: a fill hugging the glyphs (the
// fonts' ascent to descent, as an inline element's background is), a
// one-DIP ring inside its edge, and an icon over its first rune. A box
// broken over lines draws one on each line, as CSS box-decoration-break:
// clone does. It changes no layout: a TextRange's Spacing makes room for
// an icon. Atomic tokens in a composer (a skill, a mention) draw as chips
// this way.
type TextBox struct {
	Start, End int
	Background Color
	Ring       Color
	Radius     float32
	// Outset is the room the box takes on either side of its text, over
	// the space there: the text itself does not move.
	Outset float32
	// Icon, when set, draws IconSize DIPs square in IconColor, centred
	// vertically on the box and horizontally IconAt (0 to 1) across the
	// first rune's advance.
	Icon      *SVG
	IconColor Color
	IconSize  float32
	IconAt    float32
}

// TextBoxes adds boxes to a text input for this frame.
func (e *node) TextBoxes(boxes ...TextBox) *node {
	ed := e.st.editor
	if ed == nil || e.flags&flagEditable == 0 {
		return e
	}
	for _, b := range boxes {
		if b.End > b.Start {
			ed.boxes = append(ed.boxes, b)
		}
	}
	return e
}

// paintBoxes draws the boxes over runes start up to end, laid out in l at
// (x, y); local maps a rune of the text to its index in l. icons draws
// the icons (after the text) rather than the boxes (before it).
func (ed *editor) paintBoxes(p *Painter, l *text.Layout, x, y float32, start, end int, local func(int) int, icons bool) {
	if l == nil || len(ed.boxes) == 0 {
		return
	}
	for i := range ed.boxes {
		b := &ed.boxes[i]
		from, to := max(b.Start, start), min(b.End, end)
		if from >= to {
			continue
		}
		if icons {
			if b.Icon == nil || b.Start < start || b.Start >= end {
				continue
			}
			r := l.Selection(local(b.Start), local(b.Start+1))
			if len(r) == 0 {
				continue
			}
			line := boxLine(l, r[0])
			cy := y + line.Baseline - (line.Ascent-line.Descent)/2
			cx := x + r[0].X + r[0].W*b.IconAt
			s := b.IconSize
			p.Icon(b.Icon, Rect{cx - s/2, cy - s/2, s, s}, b.IconColor)
			continue
		}
		for _, r := range l.Selection(local(from), local(to)) {
			line := boxLine(l, r)
			box := Rect{x + r.X - b.Outset, y + line.Baseline - line.Ascent, r.W + 2*b.Outset, line.Ascent + line.Descent}
			if b.Background.A > 0 {
				p.Fill(box, b.Background, b.Radius)
			}
			if b.Ring.A > 0 {
				// A ring is outside the box, as box-shadow 0 0 0 1px.
				p.Stroke(Rect{box.X - 1, box.Y - 1, box.W + 2, box.H + 2}, b.Ring, b.Radius+1, 1)
			}
		}
	}
}

// boxLine is the line of l that rectangle r of its selection is on.
func boxLine(l *text.Layout, r text.Rect) *text.Line {
	mid := r.Y + r.H/2
	for i := range l.Lines {
		if ln := &l.Lines[i]; mid >= ln.Y && mid < ln.Y+ln.Height {
			return ln
		}
	}
	return &l.Lines[len(l.Lines)-1]
}
