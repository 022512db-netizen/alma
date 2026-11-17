package svg

import (
	"math"
	"slices"
	"strings"
)

// vertex is a vertex of a path that markers mark: where it is, and the
// directions of the segments into and out of it (zero where there is
// none).
type vertex struct {
	p       point
	in, out point
}

// vertices returns the vertices of a path, as section 11.6 of SVG 2 counts
// them: the ends of its segments.
func (pa *path) vertices() []vertex {
	var vs []vertex
	var cur, start point
	startIdx := -1
	seg := func(to, dout, din point) {
		if n := len(vs); n > 0 {
			vs[n-1].out = dout
		}
		vs = append(vs, vertex{p: to, in: din})
		cur = to
	}
	k := 0
	for _, op := range pa.ops {
		switch op {
		case opMove:
			p := pa.pts[k]
			k++
			vs = append(vs, vertex{p: p})
			cur, start, startIdx = p, p, len(vs)-1
		case opLine:
			p := pa.pts[k]
			k++
			d := sub(p, cur)
			seg(p, d, d)
		case opCubic:
			c1, c2, p := pa.pts[k], pa.pts[k+1], pa.pts[k+2]
			k += 3
			seg(p, firstNonZero(sub(c1, cur), sub(c2, cur), sub(p, cur)), firstNonZero(sub(p, c2), sub(p, c1), sub(p, cur)))
		case opClose:
			if cur != start {
				d := sub(start, cur)
				seg(start, d, d)
			}
			// The closing vertex turns into the first segment.
			if startIdx >= 0 && startIdx < len(vs) {
				last := len(vs) - 1
				vs[last].out = vs[startIdx].out
				if last != startIdx {
					vs[startIdx].in = vs[last].in
				}
			}
			cur = start
		}
	}
	return vs
}

func sub(a, b point) point { return point{a.x - b.x, a.y - b.y} }

func firstNonZero(ps ...point) point {
	for _, p := range ps {
		if p.x != 0 || p.y != 0 {
			return p
		}
	}
	return point{}
}

// angle returns the direction at a vertex, in degrees: the bisector of
// the directions into and out of it.
func (v vertex) angle() float64 {
	in, out := unitVec(v.in), unitVec(v.out)
	switch {
	case in == point{} && out == point{}:
		return 0
	case in == point{}:
		return deg(out)
	case out == point{}:
		return deg(in)
	}
	b := point{in.x + out.x, in.y + out.y}
	if math.Hypot(b.x, b.y) < 1e-9 {
		return deg(in)
	}
	return deg(b)
}

func unitVec(p point) point {
	l := math.Hypot(p.x, p.y)
	if l == 0 || math.IsNaN(l) {
		return point{}
	}
	return point{p.x / l, p.y / l}
}

func deg(p point) float64 { return math.Atan2(p.y, p.x) * 180 / math.Pi }

// mark turns n, a shape with markers, into a group of the shape and its
// markers.
func (c *compiler) mark(n *node, st *style) {
	vs := n.shape.path.vertices()
	if len(vs) == 0 {
		return
	}
	var marks []*node
	for i, v := range vs {
		which := 1
		switch i {
		case 0:
			which = 0
		case len(vs) - 1:
			which = 2
		}
		id := st.markers[which]
		if id == "" {
			continue
		}
		if mk := c.marker(c.ids[id], n.shape, v, which == 0, st.strokeWidth); mk != nil {
			marks = append(marks, mk)
		}
	}
	if len(marks) == 0 {
		return
	}
	sh := &node{m: identity, shape: n.shape}
	plain := c.base
	c.finish(sh, &plain)
	n.shape = nil
	n.kids = append([]*node{sh}, marks...)
}

// marker compiles a marker element m at a vertex of shape s, whose stroke
// is sw wide.
func (c *compiler) marker(m *elem, s *shape, v vertex, start bool, sw float64) *node {
	if m == nil || m.name != "marker" || slices.Contains(c.marking, m) || c.budget <= 0 {
		return nil
	}
	c.marking = append(c.marking, m)
	ctx := c.context
	c.context = s
	defer func() {
		c.marking = c.marking[:len(c.marking)-1]
		c.context = ctx
	}()
	mw, mh := c.length(m, "markerWidth", c.vw, 3), c.length(m, "markerHeight", c.vh, 3)
	if mw <= 0 || mh <= 0 {
		return nil
	}
	vb := identity
	if b, ok := parseViewBox(m.attrs["viewBox"]); ok {
		vb = viewBoxTransform(b, parseAspect(m.attrs["preserveAspectRatio"]), mw, mh)
	}
	ref := vb.apply(point{c.length(m, "refX", c.vw, 0), c.length(m, "refY", c.vh, 0)})
	var angle float64
	switch o := strings.TrimSpace(m.attrs["orient"]); o {
	case "auto":
		angle = v.angle()
	case "auto-start-reverse":
		angle = v.angle()
		if start {
			angle += 180
		}
	default:
		angle = parseAngle(o)
	}
	k := 1.0
	if strings.TrimSpace(m.attrs["markerUnits"]) != "userSpaceOnUse" {
		k = sw
	}
	st := c.domStyle(m)
	inner := &node{m: translate(v.p.x, v.p.y).mul(rotation(angle)).mul(scaling(k, k)).mul(translate(-ref.x, -ref.y)).mul(vb)}
	c.group(inner, m, st)
	if len(inner.kids) == 0 {
		return nil
	}
	plain := c.base
	c.finish(inner, &plain)
	return inner
}

// parseAngle parses an angle in degrees, or in the unit it names.
func parseAngle(v string) float64 {
	p := scanner{s: strings.TrimSpace(v)}
	n, ok := p.number()
	if !ok {
		return 0
	}
	switch strings.ToLower(p.s[p.i:]) {
	case "rad":
		return n * 180 / math.Pi
	case "grad":
		return n * 0.9
	case "turn":
		return n * 360
	}
	return n
}
