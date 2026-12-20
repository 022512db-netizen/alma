package ui

// alma patch: an element that fades as it paints. A pulse built as
// Opacity(1 - .5*Loop(...)) builds the whole window at the endless
// animations' rate (30 a second) for as long as it pulses, to change one
// element's alpha. PaintAlpha reads the alpha as the element paints
// instead: fn asks for its next frame itself (Painter.After,
// AnimationFrameRate), so the element is a part of the frame (paintPart)
// and a frame that only paints again paints it, with its children, alone.

// PaintAlpha fades the element, with its children, by what fn returns as
// it paints (0–1), over its Opacity: fn reads the frame's time
// (Painter.Now) and asks for the frame it next changes at (Painter.After,
// AnimationFrameRate), which then paints the element again without
// building the view. Unlike Opacity below 1, the children fade one by one,
// not as a group: for a lone text, icon or box, the same. fn runs once
// each time the element paints; nil fades nothing.
func (e *node) PaintAlpha(fn func(p *Painter) float32) *node {
	e.alphaFn = fn
	return e
}

// paintAlpha paints e faded by its alphaFn, noting it as a part of the
// frame when fn asks to be painted again.
func (p *Painter) paintAlpha(e *node) {
	if p.drawing || p.s != &p.rt.scene {
		// Into a layer or a canvas, or within a part: painted whole.
		p.paintAlphaNow(e)
		return
	}
	rt := p.rt
	start, state, uses := len(p.s.Ops), *p, rt.text.TransientUses()
	p.drawing, p.asked = true, false
	p.paintAlphaNow(e)
	p.drawing = false
	if p.asked {
		rt.partTransient += rt.text.TransientUses() - uses
		rt.drawn = append(rt.drawn, paintPart{e: e, alpha: true, start: start, end: len(p.s.Ops), painter: state,
			under: append([]opaqueBox(nil), state.under...), holes: append([]Rect(nil), state.holes...)})
	}
}

// paintAlphaNow paints e faded by its alphaFn into the scene.
func (p *Painter) paintAlphaNow(e *node) {
	a := e.alphaFn(p)
	saved := p.opacity
	p.opacity *= min(max(a, 0), 1)
	e.alphaing = true
	p.element(e)
	e.alphaing = false
	p.opacity = saved
}
