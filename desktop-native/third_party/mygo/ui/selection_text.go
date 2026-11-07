package ui

import "github.com/egoist/mygo/internal/text"

// selectedText paints the glyphs of l under r again in the theme's
// SelectionText, clipped to r, over the text already painted in its own
// color: a browser recolors selected text the same way, a glyph cut by the
// selection's edge taking both colors. Nothing happens while SelectionText
// is zero.
func (p *Painter) selectedText(l *text.Layout, r Rect, x, y float32, ts textStyle) {
	c := p.Theme().SelectionText
	if c == Transparent || r.W <= 0 || r.H <= 0 {
		return
	}
	saved := p.clip
	p.pushClip(r, [4]float32{})
	p.textForeground(l, x, y, c, ts, nil)
	p.popClip()
	p.clip = saved
}

// inputSelection is r, a selection rectangle of a single-line field's
// layout l, cut to the font's ascent and descent: an <input> highlights
// the glyphs' content area, not the taller line box a text area fills.
// The layout's origin is oy DIPs down the window.
func (p *Painter) inputSelection(l *text.Layout, r text.Rect, oy float32) text.Rect {
	if len(l.Lines) == 0 {
		return r
	}
	line := l.Lines[0]
	a, d, snap := line.Ascent, line.Descent, float32(0)
	if cssPixelText && p.scale != 1 {
		// Chromium's content area: the font's ascent and descent rounded
		// (SimpleFontData), above and below the baseline its glyphs
		// snap to (textSnap).
		a, d, snap = round(a), round(d), p.textSnap(oy+line.Baseline)
	}
	if h := a + d; h > 0 && h < r.H {
		r.Y, r.H = line.Baseline+snap-a, h
	}
	return r
}
