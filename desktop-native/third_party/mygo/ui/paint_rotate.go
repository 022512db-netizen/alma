package ui

import (
	"time"

	"github.com/egoist/mygo/internal/animtrace"
)

// alma patch: endless animations read as the frames paint. A spinner
// built as Rotate(Spin(key, period)), or a pulse as Opacity from Loop,
// builds the whole window on the endless animations' grid (30 frames a
// second, 10 behind another app) for as long as it shows, to turn one
// icon or fade one element. PaintLoop is Loop read as an element paints:
// its fn asks for the grid's next frame itself (Painter.After), so the
// element is a part of the frame (paintPart) and a frame that only paints
// again paints it alone. Spinning and PaintRotate turn an Icon that way.

// PaintLoop is Loop read as the element paints rather than as it is
// built: the returned fn gives the progress (0–1, along ease) of the
// animation key at the frame being painted (Painter.Now) and asks for the
// next frame of the endless animations' grid (30 a second, 10 behind
// another app), as Loop does from the build. The animation starts when
// key is first asked for, by Loop or PaintLoop, so a Loop moved to paint
// keeps its phase. Call fn from a Draw callback or PaintAlpha, in every
// frame it paints; it asks for nothing when not painted, as out of view.
func (e *node) PaintLoop(key any, period time.Duration, ease Easing) func(p *Painter) float32 {
	start := e.loopStart(key)
	per := max(period, time.Millisecond)
	return func(p *Painter) float32 {
		now := p.Now()
		p.loopFrame()
		return ease(float32(now.Sub(start)%per) / float32(per))
	}
}

// loopStart returns when the endless animation key of e started, starting
// it now when it had not.
func (e *node) loopStart(key any) time.Time {
	st := e.st
	if st.anims == nil {
		st.anims = map[any]*anim{}
	}
	a := st.anims[key]
	if a == nil {
		a = &anim{start: e.c.now}
		st.anims[key] = a
	}
	return a.start
}

// loopFrame asks for the element painting to be painted again on the next
// frame of the endless animations' grid, as context.loopFrame asks for the
// view to be built then.
func (p *Painter) loopFrame() {
	animtrace.Ask("paint-loop")
	tick := time.Second / loopFPS
	if !p.rt.windowFocus() {
		tick = time.Second / loopFPSBackground
	}
	now := p.Now()
	p.After(tick - time.Duration(now.UnixNano()%int64(tick)))
}

// PaintSpin is Spin read as the element paints: the returned fn gives the
// angle of the loading spinner key, turning once every period, at the frame
// being painted, and asks for the next frame of the endless animations'
// grid. While the desktop asks for less motion (Preferences.ReduceMotion)
// it gives 0 and asks for no frames, as Spin. For a spinner a Draw
// callback paints; an Icon turns with Spinning.
func (e *node) PaintSpin(key any, period time.Duration) func(p *Painter) float32 {
	if e.c.rt.preferences().ReduceMotion {
		return spinStill
	}
	loop := e.PaintLoop(key, period, Linear)
	return func(p *Painter) float32 { return loop(p) * 360 }
}

func spinStill(*Painter) float32 { return 0 }

// Spinning turns the element as Rotate(Spin(key, period)) does, a turn
// every period or none under ReduceMotion, the spin's angle read as it
// paints: it then paints again alone, on the endless animations' grid,
// without building the view. An Icon turns its artwork; another element
// turns its box, with its children, about its TransformOrigin
// (PaintTransform), unless a transform was given it before, which the
// spin must follow: then it turns as Rotate(Spin(key, period)), built
// every frame.
func (e *node) Spinning(key any, period time.Duration) *node {
	return e.SpinningOf(e, key, period)
}

// SpinningOf is Spinning with the spin of host (Rotate(host.Spin(key,
// period))): its phase, which starts when host first spins key, carries on
// across the icons that come and go in it.
func (e *node) SpinningOf(host *node, key any, period time.Duration) *node {
	if host == nil {
		host = e
	}
	if e.kind != kindIcon {
		if e.transform.set() || host.c.rt.preferences().ReduceMotion {
			return e.Rotate(host.Spin(key, period))
		}
		// alma patch: turned as it paints, as Rotate(Spin) would turn it.
		spin := host.PaintSpin(key, period)
		return e.PaintTransform(func(p *Painter, _ Rect) Transform { return Rotation(spin(p)) })
	}
	if host.c.rt.preferences().ReduceMotion {
		return e
	}
	return e.PaintRotate(host.PaintSpin(key, period))
}

// PaintRotate turns an Icon's artwork, as Rotate does, by the degrees fn
// returns as it paints: fn reads the frame's time (Painter.Now) and asks for
// the frame it next changes at (Painter.After), which then paints the icon
// again without building the view. fn runs once each time the icon paints;
// nil turns it by nothing more. Only an Icon turns: other elements paint
// as they are.
func (e *node) PaintRotate(fn func(p *Painter) float32) *node {
	if e.kind == kindIcon {
		e.rotateFn = fn
	}
	return e
}

// paintRotate paints e turned by its rotateFn, noting it as a part of the
// frame when fn asks to be painted again.
func (p *Painter) paintRotate(e *node) {
	if p.drawing || p.s != &p.rt.scene {
		// Into a layer or a canvas, or within a part: painted whole.
		p.paintRotateNow(e)
		return
	}
	rt := p.rt
	start, state, uses := len(p.s.Ops), *p, rt.text.TransientUses()
	p.drawing, p.asked = true, false
	p.paintRotateNow(e)
	p.drawing = false
	if p.asked {
		rt.partTransient += rt.text.TransientUses() - uses
		rt.drawn = append(rt.drawn, paintPart{e: e, rotate: true, start: start, end: len(p.s.Ops), painter: state,
			under: append([]opaqueBox(nil), state.under...), holes: append([]Rect(nil), state.holes...)})
	}
}

// paintRotateNow paints e turned by what its rotateFn returns into the
// scene, over the rotation Rotate gave it.
func (p *Painter) paintRotateNow(e *node) {
	saved := e.rotate
	e.rotate += e.rotateFn(p)
	e.rotating = true
	p.element(e)
	e.rotating = false
	e.rotate = saved
}
