package ui

import (
	"math"

	"github.com/egoist/mygo/internal/scene"
)

// Group opacity: an element less than opaque (Opacity, Disabled, a pose
// fading it) fades as a whole, as CSS's opacity does. Its subtree renders
// into a layer, composited at the element's opacity, so a filled button's
// label fades with the fill rather than again over a fill already faded.
// Only a subtree with more than one thing painting takes the layer: one
// alone fades the same either way.
//
// Any size fades so, and so does a fade in motion: the layer is a canvas
// (render to texture on the GPU, Canvas), so a frame of a fade costs one
// render pass more and draws the same operations. What keeps it cheap:
//
//   - The layer holds only what shows of the element: an untransformed one
//     renders the part of its area within the painter's clip, so a block
//     taller than the window, or a pane scrolled half out, takes a layer no
//     larger than the window.
//   - The layer is the element's from frame to frame (its state's
//     groupLayer), sized in steps (layerSide), so a fade draws into the
//     same texture every frame and allocates nothing.
//   - An element done fading gives its layer back to the engine's pool
//     (groupPool), where the next element to fade, as the next message
//     block fading in, takes it with its texture.
//
// Fading op by op still, as before: an element with a backdrop blur of
// its own (in a layer it would blur the layer, empty, rather than the
// window behind), a subtree holding a web view (which a layer does not
// show), and a transformed element larger than a GPU texture.

// groupScan is how many elements groupNeeded looks at before it takes a
// subtree for one that overlaps.
const groupScan = 256

// groupPoolSize is how many layers the pool keeps for elements to fade.
const groupPoolSize = 4

// ownAlpha is the opacity e fades its subtree by: half when disabled, its
// Opacity, and what a pose fading it leaves.
func (e *node) ownAlpha() float32 {
	a := float32(1)
	if e.flags&flagDisabled != 0 && !e.m3NoDim {
		a *= 0.5
	}
	if e.opacitySet {
		a *= e.opacity
	}
	if e.poseFade > 0 {
		a *= 1 - e.poseFade
	}
	return a
}

// paintsItself reports whether n draws anything of its own.
func (n *node) paintsItself() bool {
	return n.kind != kindBox || n.bg.A > 0 || n.fill != fillColor || n.hasBorder() ||
		len(n.shadows) > 0 || n.paintFn != nil || n.paintAfterFn != nil || n.backdrop > 0 ||
		n.effect != nil || n.cache != nil
}

// groupNeeded reports whether e's subtree paints more than one thing, so
// that faded op by op, overlapping draws would show through each other,
// and can fade in a layer: not when e blurs its backdrop, nor when a web
// view shows in the subtree.
func groupNeeded(e *node) bool {
	if e.backdrop > 0 {
		return false
	}
	seen, painting := 0, 0
	need, can := false, true
	// walk reports whether the walk is done: need or !can found, or the
	// scan's budget spent (then need, as it was before web views).
	var walk func(n *node) bool
	walk = func(n *node) bool {
		if n.hidden || n.flags&flagInvisible != 0 {
			return false
		}
		if n.webView != nil {
			can = false
			return true
		}
		if seen++; seen > groupScan {
			need = true
			return true
		}
		if n.paintsItself() {
			if painting++; painting > 1 {
				need = true
			}
		}
		if n.kind == kindText {
			return false // its runs paint with it
		}
		for ch := n.first; ch != nil; ch = ch.next {
			if walk(ch) {
				return true
			}
		}
		return false
	}
	walk(e)
	return need && can
}

// releaseGroup gives e's layer back to the pool, once e no longer fades in
// one.
func (rt *engine) releaseGroup(e *node) {
	cv := e.st.groupLayer
	if cv == nil {
		return
	}
	e.st.groupLayer = nil
	if len(rt.groupPool) < groupPoolSize {
		rt.groupPool = append(rt.groupPool, cv)
	}
}

// groupCanvas returns e's layer, at least w×h pixels: the one it had, else
// one from the pool, else a new one.
func (rt *engine) groupCanvas(e *node, w, h int) *Canvas {
	cv := e.st.groupLayer
	if cv == nil {
		if n := len(rt.groupPool); n > 0 {
			cv = rt.groupPool[n-1]
			rt.groupPool[n-1] = nil
			rt.groupPool = rt.groupPool[:n-1]
		} else {
			cv = NewCanvas(layerSide(w), layerSide(h))
		}
		e.st.groupLayer = cv
	}
	if cv.img.W < w || cv.img.H < h || cv.img.W-w >= 2*effectLayerStep || cv.img.H-h >= 2*effectLayerStep {
		// Resized in place: renderers keep the texture's identity.
		cv.resize(layerSide(w), layerSide(h))
	}
	// Drawn anew in every frame that shows it.
	cv.img.Transient = true
	return cv
}

// paintGroup paints e and its subtree into a layer composited at e's
// opacity, when it fades and paints more than one thing, and reports
// whether it did.
func (p *Painter) paintGroup(e *node) bool {
	if e.grouping {
		return false
	}
	a := e.ownAlpha()
	if a >= 1 || p.opacity*a <= 0.001 || !groupNeeded(e) {
		p.rt.releaseGroup(e)
		return false
	}
	from := keptLayer{}.area(e)
	if !e.world.Set {
		// Untransformed, e's space is the painter's: only what shows
		// within the clip renders.
		from = intersect(from, p.clip)
	}
	if e.w <= 0 || e.h <= 0 || from.W <= 0 || from.H <= 0 || !p.visible(from, 4) {
		return true
	}
	s := p.scale
	x0 := float32(math.Floor(float64(from.X * s)))
	y0 := float32(math.Floor(float64(from.Y * s)))
	x1 := float32(math.Ceil(float64((from.X + from.W) * s)))
	y1 := float32(math.Ceil(float64((from.Y + from.H) * s)))
	w, h := int(x1-x0), int(y1-y0)
	if w <= 0 || h <= 0 || w > maxEffectLayer || h > maxEffectLayer {
		// Transformed and too large to render apart: faded op by op.
		p.rt.releaseGroup(e)
		return false
	}
	cv := p.rt.groupCanvas(e, w, h)
	dx, dy := -x0/s, -y0/s
	world := e.world
	cv.drawPart(p, s, w, h, func(cp *Painter) {
		e.grouping = true
		cp.snapY, cp.snapX = p.snapY-dy, p.snapX-dx // its text and boxes snap where they would in place
		shift(e, dx, dy)
		if world.Set {
			unworld(e, world, dx, dy)
		}
		cp.element(e)
		if world.Set {
			restoreVisual(e)
		}
		shift(e, -dx, -dy)
		e.grouping = false
	})
	area := Rect{X: x0 / s, Y: y0 / s, W: float32(w) / s, H: float32(h) / s}
	rect := p.snap(area)
	if p.transform.Set {
		rect = scene.Rect{X: x0, Y: y0, W: float32(w), H: float32(h)}
	}
	p.add(scene.Op{Kind: scene.OpImage, Rect: rect, Image: cv.img, Src: scene.Rect{W: float32(w), H: float32(h)}, Opacity: p.opacity * a})
	return true
}
