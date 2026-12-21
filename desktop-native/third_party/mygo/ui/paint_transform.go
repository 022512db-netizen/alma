package ui

import "github.com/egoist/mygo/internal/scene"

// alma patch: an element that moves as it paints. A sweep built as
// Translate(x(Loop(...)), 0), or a box turned by Rotate(Spin(...)), builds
// the whole window on the endless animations' grid (30 frames a second)
// for as long as it moves, to move one element. PaintTransform reads the
// transform as the element paints instead: fn asks for its next frame
// itself (Painter.After, PaintLoop), so the element is a part of the
// frame (paintPart) and a frame that only paints again paints it, with
// its children, alone.

// PaintTransform transforms the element, with its children, by what fn
// returns as it paints, before the transform it was given (Translate,
// Rotate, Transform, its pose), about its TransformOrigin: an element with
// no other transform moves as with Transform(fn(p, box)). fn gets the
// element's border box as it is laid out in the frame painting, as a Draw
// callback does, so a move measured in it (a third of a track, as
// WidthPercent sizes a bar in it) follows the layout without building
// the view; it reads the frame's time (Painter.Now) and asks for the
// frame it next changes at (Painter.After, PaintLoop's fn), which then
// paints the element again without building the view. fn runs once each
// time the element paints; nil moves nothing. Only what it paints moves:
// the pointer finds the element, and LayoutBounds reckons with it, where
// it is without fn's transform. It is painted wherever it moves to, never
// skipped as out of view; in a layer (Cache, Opacity over overlapping
// children, an effect), whose bitmap is laid out from where it is without
// fn's transform, within half its larger side around it, as far as it
// turns about its center: what moves farther than that shows within an
// ancestor that clips it, as an indeterminate bar within its track.
func (e *node) PaintTransform(fn func(p *Painter, box Rect) Transform) *node {
	e.xformFn = fn
	return e
}

// PaintTranslate moves the element, with its children, by the x and y
// DIPs fn returns as it paints, as Translate does from the build: see
// PaintTransform.
func (e *node) PaintTranslate(fn func(p *Painter, box Rect) (x, y float32)) *node {
	if fn == nil {
		return e.PaintTransform(nil)
	}
	return e.PaintTransform(func(p *Painter, box Rect) Transform { return Translation(fn(p, box)) })
}

// paintTransform paints e transformed by its xformFn, noting it as a part
// of the frame when fn asks to be painted again.
func (p *Painter) paintTransform(e *node) {
	if p.drawing || p.s != &p.rt.scene {
		// Into a layer or a canvas, or within a part: painted whole.
		p.paintTransformNow(e)
		return
	}
	rt := p.rt
	start, state, uses := len(p.s.Ops), *p, rt.text.TransientUses()
	p.drawing, p.asked = true, false
	p.paintTransformNow(e)
	p.drawing = false
	if p.asked {
		rt.partTransient += rt.text.TransientUses() - uses
		rt.drawn = append(rt.drawn, paintPart{e: e, xform: true, start: start, end: len(p.s.Ops), painter: state,
			under: append([]opaqueBox(nil), state.under...), holes: append([]Rect(nil), state.holes...)})
	}
}

// paintTransformNow paints e transformed by what its xformFn returns into
// the scene. Its world becomes world · T(origin) · fn · T(-origin), and
// those inside it follow (as pose.go's updateWorld), in whatever space
// the painting is in: a layer's shifts positions and worlds alike
// (rebaseWorlds), so the product holds there too. The worlds are put back
// after.
func (p *Painter) paintTransformNow(e *node) {
	m := e.xformFn(p, Rect{e.x, e.y, e.w, e.h}).flat()
	if !m.Set {
		e.xforming = true
		p.element(e)
		e.xforming = false
		return
	}
	ox, oy := float32(0.5), float32(0.5)
	if e.originSet {
		ox, oy = e.originX, e.originY
	}
	x, y := e.x+ox*e.w, e.y+oy*e.h
	rt := p.rt
	mark := len(rt.worldStack)
	rt.worldStack = append(rt.worldStack, e.world)
	e.world = e.world.Mul(scene.Translation(x, y).Mul(m).Mul(scene.Translation(-x, -y)))
	if p.s != &rt.scene && nearIdentity(e.world) {
		// As rebaseWorlds leaves the worlds in a layer: one that comes to
		// the identity (a bob at rest) paints as untransformed, its
		// boxes snapped to whole pixels as they are there.
		e.world = scene.Affine{}
	}
	for ch := e.first; ch != nil; ch = ch.next {
		ch.paintWorld()
	}
	e.xforming = true
	p.element(e)
	e.xforming = false
	rt.restoreWorlds(e, mark)
}

// paintWorld sets e's world, and those inside it, from its parent's, as
// commit does, pushing the worlds they had onto rt.worldStack in the
// order restoreWorlds pops them.
func (e *node) paintWorld() {
	e.c.rt.worldStack = append(e.c.rt.worldStack, e.world)
	w := e.transformAt(e.x, e.y)
	if e.parent != nil && e != e.c.overlay {
		w = e.parent.world.Mul(w)
	}
	e.world = w
	for ch := e.first; ch != nil; ch = ch.next {
		ch.paintWorld()
	}
}
