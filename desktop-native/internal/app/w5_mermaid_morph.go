package app

// mermaidMorph.ts: while a diagram streams, each new render morphs from
// the one shown instead of replacing it:
//   - the SVG's top-level elements are matched across renders by tag,
//     class and beautiful-mermaid's identity attributes (data-id,
//     data-from, data-to, data-label, data-actor, data-entity1/2), with
//     repeats told apart by order;
//   - a matched element glides from its old bounding-box centre to the
//     new one; a polyline with as many points as before has its points
//     lerped, so edges stretch with their ends;
//   - new elements fade in, removed ones go at once;
//   - the diagram's size lerps along;
//   - all over 200ms, easeOutCubic (cubic-bezier(.33,1,.68,1)).

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const w5MerMorphDur = 200 * time.Millisecond

// w5MerSrc is what a beautiful-mermaid diagram was compiled from.
type w5MerSrc struct {
	doc *m2SvgDoc
	col merColors
}

var w5MerReg = struct {
	sync.Mutex
	m map[*merDiagram]w5MerSrc
}{m: map[*merDiagram]w5MerSrc{}}

// w5MerRegister records d's source, so a later render can morph from it.
func w5MerRegister(d *merDiagram, doc *m2SvgDoc, col merColors) {
	w5MerReg.Lock()
	defer w5MerReg.Unlock()
	if len(w5MerReg.m) > 512 {
		w5MerReg.m = map[*merDiagram]w5MerSrc{}
	}
	w5MerReg.m[d] = w5MerSrc{doc, col}
}

func w5MerLookup(d *merDiagram) (w5MerSrc, bool) {
	w5MerReg.Lock()
	defer w5MerReg.Unlock()
	s, ok := w5MerReg.m[d]
	return s, ok
}

type w5MerState struct {
	runs map[*msgMdBlock]*w5MerRun
}

// w5MerRun is one block's morph: from the diagram it showed to target.
type w5MerRun struct {
	target *merDiagram
	start  time.Time // zero when settled
	fromW  float32
	fromH  float32
	parts  []w5MerPart
	cp     *m2SvgCompiler
	rootSt *m2SvgStyle
}

// w5MerPart is a top-level element of the new render and how it moves.
type w5MerPart struct {
	el     *m2SvgEl
	ops    []m2SvgOp
	dx, dy float32   // glide from (dx, dy) off its place
	from   []float32 // lerped points, from these
	to     []float32
	fade   bool
}

// w5MerMorph is the diagram to draw this frame for the block st whose
// current render is d.
func (a *App) w5MerMorph(c *ui.Context, st *msgMdBlock, d *merDiagram) *merDiagram {
	if d == nil {
		return d
	}
	ms := &a.w5().mer
	if ms.runs == nil {
		ms.runs = map[*msgMdBlock]*w5MerRun{}
	}
	run := ms.runs[st]
	if run == nil {
		if len(ms.runs) > 64 {
			ms.runs = map[*msgMdBlock]*w5MerRun{}
		}
		ms.runs[st] = &w5MerRun{target: d}
		return d
	}
	if d != run.target {
		old := run.target
		run.target, run.start, run.parts = d, time.Time{}, nil
		if os, ok := w5MerLookup(old); ok {
			if ns, ok := w5MerLookup(d); ok && w5MerPrepare(run, os, ns) {
				run.start, run.fromW, run.fromH = c.Now(), old.w, old.h
			}
		}
	}
	if run.start.IsZero() {
		return d
	}
	t := float32(c.Now().Sub(run.start)) / float32(w5MerMorphDur)
	if t >= 1 {
		run.start, run.parts = time.Time{}, nil
		return d
	}
	c.AnimationFrame()
	k := 1 - float32(math.Pow(float64(1-t), 3)) // easeOutCubic
	return w5MerFrame(run, k)
}

// w5MerFrame is the morph at progress k.
func w5MerFrame(run *w5MerRun, k float32) *merDiagram {
	d := run.target
	w := run.fromW + (d.w-run.fromW)*k
	h := run.fromH + (d.h-run.fromH)*k
	return &merDiagram{w: w, h: h, draw: func(p *ui.Painter, x, y float32) {
		for i := range run.parts {
			pt := &run.parts[i]
			switch {
			case pt.from != nil:
				for _, op := range w5MerLerpOps(run, pt, k) {
					op(p, x, y)
				}
			case pt.fade:
				for _, op := range w5MerCompile(run, pt.el, k) {
					op(p, x, y)
				}
			default:
				ox, oy := pt.dx*(1-k), pt.dy*(1-k)
				for _, op := range pt.ops {
					op(p, x+ox, y+oy)
				}
			}
		}
	}}
}

// w5MerPrepare measures the old render and matches the new one's parts.
func w5MerPrepare(run *w5MerRun, os, ns w5MerSrc) bool {
	type was struct {
		cx, cy float32
		ok     bool
		pts    []float32
	}
	old := map[string]was{}
	occ := map[string]int{}
	for _, el := range w5MerTop(os.doc) {
		cx, cy, ok := w5MerCenter(el)
		old[w5MerKey(el, occ)] = was{cx, cy, ok, w5MerPoints(el)}
	}
	if len(old) == 0 {
		return false
	}
	cp := &m2SvgCompiler{doc: ns.doc}
	base := &m2SvgStyle{props: map[string]string{"fill": "black"}, vars: m2SvgVars(ns.col), alpha: 1}
	run.cp, run.rootSt = cp, ns.doc.computed(ns.doc.root, base)
	occ = map[string]int{}
	for _, el := range w5MerTop(ns.doc) {
		pt := w5MerPart{el: el}
		o, ok := old[w5MerKey(el, occ)]
		switch {
		case !ok:
			pt.fade = true
		default:
			np := w5MerPoints(el)
			if o.pts != nil && np != nil && len(o.pts) == len(np) {
				for i := range np {
					if np[i] != o.pts[i] {
						pt.from, pt.to = o.pts, np
						break
					}
				}
				break
			}
			if cx, cy, ok2 := w5MerCenter(el); ok2 && o.ok {
				if dx, dy := o.cx-cx, o.cy-cy; w5Abs(dx) > .5 || w5Abs(dy) > .5 {
					pt.dx, pt.dy = dx, dy
				}
			}
		}
		if !pt.fade && pt.from == nil {
			cp.walk(el, run.rootSt, &pt.ops)
		}
		run.parts = append(run.parts, pt)
	}
	return true
}

// w5MerCompile compiles el with its opacity multiplied by alpha.
func w5MerCompile(run *w5MerRun, el *m2SvgEl, alpha float32) []m2SvgOp {
	st := *run.rootSt
	st.alpha *= alpha
	var ops []m2SvgOp
	run.cp.walk(el, &st, &ops)
	return ops
}

// w5MerLerpOps compiles a copy of the part's element with its points at k.
func w5MerLerpOps(run *w5MerRun, pt *w5MerPart, k float32) []m2SvgOp {
	var b strings.Builder
	for i := 0; i+1 < len(pt.to); i += 2 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.FormatFloat(float64(pt.from[i]+(pt.to[i]-pt.from[i])*k), 'f', 3, 32))
		b.WriteByte(',')
		b.WriteString(strconv.FormatFloat(float64(pt.from[i+1]+(pt.to[i+1]-pt.from[i+1])*k), 'f', 3, 32))
	}
	el := *pt.el
	el.attr = make(map[string]string, len(pt.el.attr))
	for n, v := range pt.el.attr {
		el.attr[n] = v
	}
	el.attr["points"] = b.String()
	return w5MerCompile(run, &el, 1)
}

// w5MerTop is the root's drawn children.
func w5MerTop(doc *m2SvgDoc) []*m2SvgEl {
	var out []*m2SvgEl
	for _, el := range doc.root.kids {
		if el.isTxt || el.tag == "style" || el.tag == "defs" {
			continue
		}
		out = append(out, el)
	}
	return out
}

// w5MerKey is keyOf: identity attributes, numbered by occurrence.
func w5MerKey(el *m2SvgEl, occ map[string]int) string {
	parts := []string{el.tag, el.attr["class"]}
	has := false
	for _, n := range []string{"data-id", "data-from", "data-to", "data-label", "data-actor", "data-entity1", "data-entity2"} {
		if v, ok := el.attr[n]; ok {
			has = true
			parts = append(parts, n+"="+v)
		}
	}
	if !has {
		parts = append(parts, "#anon")
	}
	base := strings.Join(parts, "|")
	n := occ[base]
	occ[base] = n + 1
	return base + "|" + strconv.Itoa(n)
}

// w5MerPoints is a points attribute's numbers, or nil.
func w5MerPoints(el *m2SvgEl) []float32 {
	v, ok := el.attr["points"]
	if !ok {
		return nil
	}
	n := m2SvgNums(v)
	if len(n) < 4 {
		return nil
	}
	return n
}

// w5MerCenter is the centre of el's bounding box, as getBBox measures it:
// the shapes and text anchors of its subtree, through the translations of
// its descendants.
func w5MerCenter(el *m2SvgEl) (cx, cy float32, ok bool) {
	x0, y0 := float32(math.Inf(1)), float32(math.Inf(1))
	x1, y1 := float32(math.Inf(-1)), float32(math.Inf(-1))
	add := func(x, y float32) {
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	cp := &m2SvgCompiler{}
	var walk func(e *m2SvgEl, ox, oy float32, own bool)
	walk = func(e *m2SvgEl, ox, oy float32, own bool) {
		if e.isTxt {
			return
		}
		if !own {
			tx, ty := w5MerTranslate(e.attr["transform"])
			ox, oy = ox+tx, oy+ty
		}
		switch e.tag {
		case "g", "svg", "a":
			for _, k := range e.kids {
				walk(k, ox, oy, false)
			}
		case "text":
			add(ox+m2Attr(e, "x"), oy+m2Attr(e, "y"))
		case "rect":
			x, y := ox+m2Attr(e, "x"), oy+m2Attr(e, "y")
			add(x, y)
			add(x+m2Attr(e, "width"), y+m2Attr(e, "height"))
		case "circle":
			r := m2Attr(e, "r")
			add(ox+m2Attr(e, "cx")-r, oy+m2Attr(e, "cy")-r)
			add(ox+m2Attr(e, "cx")+r, oy+m2Attr(e, "cy")+r)
		case "ellipse":
			rx, ry := m2Attr(e, "rx"), m2Attr(e, "ry")
			add(ox+m2Attr(e, "cx")-rx, oy+m2Attr(e, "cy")-ry)
			add(ox+m2Attr(e, "cx")+rx, oy+m2Attr(e, "cy")+ry)
		default:
			if g, ok := cp.geom(e); ok {
				for _, q := range g.pts {
					add(ox+q[0], oy+q[1])
				}
			}
		}
	}
	walk(el, 0, 0, true) // getBBox leaves the element's own transform out
	if x0 > x1 {
		return 0, 0, false
	}
	return (x0 + x1) / 2, (y0 + y1) / 2, true
}

// w5MerTranslate is a transform's translate(x[, y]), else 0, 0.
func w5MerTranslate(s string) (float32, float32) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "translate(") {
		return 0, 0
	}
	end := strings.IndexByte(s, ')')
	if end < 0 {
		return 0, 0
	}
	n := m2SvgNums(s[len("translate("):end])
	switch len(n) {
	case 1:
		return n[0], 0
	case 0:
		return 0, 0
	}
	return n[0], n[1]
}

func w5Abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
