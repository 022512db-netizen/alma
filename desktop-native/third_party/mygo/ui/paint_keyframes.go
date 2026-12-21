package ui

// alma patch: keyframes read as the element paints. An endless sequence
// built as Translate(0, Keyframes(...)) builds the whole window on the
// endless animations' grid for as long as it plays; PaintKeyframes gives
// the same values to a PaintTransform or PaintAlpha fn instead, which then
// paints the element again alone (paintPart).

// PaintKeyframes is Keyframes read as the element paints: it starts (or
// restarts, when Run changed) the sequence key as Keyframes does, from the
// build, and the returned fn gives its value at the frame being painted
// (Painter.Now), asking for the next frame while it plays: on the endless
// animations' grid when it repeats for ever, as Keyframes does, else at
// the display's rate. Keyframes and PaintKeyframes of the same key play
// one sequence. Under reduced motion it gives the final value and asks for
// nothing. Call fn from a PaintTransform, PaintAlpha or Draw fn, in every
// frame it paints; it asks for nothing when not painted, as out of view.
func (e *node) PaintKeyframes(key any, frames []Keyframe, options ...KeyframeOptions) func(p *Painter) float32 {
	s := e.sequenceFor(key, frames, options)
	if s == nil {
		v := frames[0].Value
		return func(*Painter) float32 { return v }
	}
	rt := e.c.rt
	if !s.done && rt.preferences().ReduceMotion {
		s.value, s.done, s.rested = s.final(), true, rt.frame
	}
	if s.done {
		v := s.value
		return func(*Painter) float32 { return v }
	}
	forever := s.options.Repeat == RepeatForever
	return func(p *Painter) float32 {
		v, done := s.sample(p.Now())
		switch {
		case done:
		case forever:
			p.loopFrame()
		default:
			p.AnimationFrame()
		}
		return v
	}
}
