package ui

// alma patch: text whose gradient is read as it paints. A light sweeping
// over a label was a shader Effect: the label drawn into a bitmap, the
// bitmap through the shader, thirty times a second, on the GPU alone. A
// gradient that moves needs neither: PaintTextGradient asks for the text's
// gradient as the element paints, so the text is a part of the frame
// (paintPart), draws straight into the window, and what changes on screen
// is its glyphs, not its box.

// PaintTextGradient paints the element's text with the linear gradient fn
// returns as it paints, as TextLinearGradient does with one known when the
// view is built: across the element's box, which fn gets, in place of its
// text color. fn reads the frame's time (Painter.Now) and asks for the
// frame the gradient next changes at (Painter.After, AnimationFrameRate),
// which then paints the text again without building the view. The
// gradient's Stops are read before fn runs again: fn may keep one slice
// and fill it anew. A TextColor or TextLinearGradient set on the element
// gives way to it; nil paints the text as they say.
func (e *node) PaintTextGradient(fn func(p *Painter, box Rect) LinearGradient) *node {
	e.gradFn = fn
	return e
}

// paintTextGradient paints e with the gradient of its gradFn, noting it as
// a part of the frame when fn asks to be painted again.
func (p *Painter) paintTextGradient(e *node) {
	if p.drawing || p.s != &p.rt.scene {
		// Into a layer or a canvas, or within a part: painted whole.
		p.paintTextGradientNow(e)
		return
	}
	rt := p.rt
	start, state, uses := len(p.s.Ops), *p, rt.text.TransientUses()
	p.drawing, p.asked = true, false
	p.paintTextGradientNow(e)
	p.drawing = false
	if p.asked {
		rt.partTransient += rt.text.TransientUses() - uses
		rt.drawn = append(rt.drawn, paintPart{e: e, textGrad: true, start: start, end: len(p.s.Ops), painter: state,
			under: append([]opaqueBox(nil), state.under...), holes: append([]Rect(nil), state.holes...)})
	}
}

// paintTextGradientNow paints e with the gradient of its gradFn into the
// scene.
func (p *Painter) paintTextGradientNow(e *node) {
	gr := e.gradients()
	gr.textLinear, gr.textGrad = e.gradFn(p, Rect{e.x, e.y, e.w, e.h}), true
	e.grading = true
	p.element(e)
	e.grading = false
}
