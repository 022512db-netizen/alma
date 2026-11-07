package app

// ELK-layered-style placement for flowcharts (messages_md_mermaid.go).
// Electron lays them out with beautiful-mermaid, which runs ELK's layered
// algorithm (layout-engine.ts: nodeNode 28, edgeNode 10, edgeEdge 12,
// bk.fixedAlignment BALANCED, ORTHOGONAL routing) and then bundles
// fan-out / fan-in edges into shared trunks (bundleEdgePaths). This file
// ports the parts that show: long edges become chains of dummy nodes,
// layers are reordered by barycenter sweeps that keep the fewest
// crossings, nodes are placed across the flow by Brandes-Köpf (four
// alignments, balanced), and edges are routed orthogonally through their
// dummies, out of ports spread along the node's side.
//
// Along the flow the native layer spacing (48, more for labels) stays:
// ELK's routing-slot spacing, after beautiful-mermaid snaps each layer to
// the middle of its range, has no simple rule.

import (
	"math"
	"sort"
)

const (
	mzElkNodeNode = 28 // elk.spacing.nodeNode
	mzElkEdgeNode = 10 // elk.spacing.edgeNode (ELK's default)
	mzElkEdgeEdge = 12 // elk.spacing.edgeEdge
	mzElkPad      = 24 // mermaidRender's padding, as merFlowchart's pad
)

// mzElkRoute is an edge's orthogonal path, in layout space (along the
// flow, across it) before merFlowchart flips BT/RL and pads.
type mzElkRoute struct {
	pts   []float32 // along, across pairs
	horiz bool
	flip  bool
	span  float32 // the along extent a BT/RL flip mirrors in
}

// mzElkSize sizes a plain flowchart node as estimateNodeSize does: the
// label plus 20/10 padding, a diamond a square max(w,h)+24, a circle the
// rectangle's diagonal + 8, a cylinder 14 taller, at least 60x36.
func mzElkSize(n *merNode) {
	if n.pol != nil {
		return
	}
	w, h := n.text.w+40, n.text.h+20
	switch n.shape {
	case "diamond":
		s := max(w, h) + 24
		w, h = s, s
	case "circle":
		d := float32(math.Ceil(math.Sqrt(float64(w*w+h*h)))) + 8
		w, h = d, d
	case "hexagon":
		w += 20
	case "flag":
		w += 12
	case "cylinder":
		h += 14
	default:
		if n.shape != "" && n.shape != "rect" && n.shape != "round" && n.shape != "stadium" && n.shape != "subroutine" {
			return
		}
	}
	n.w, n.h = max(w, 60), max(h, 36)
}

// mzElkV is a node of the layered graph: a diagram node or a dummy on a
// long edge.
type mzElkV struct {
	n          *merNode
	layer, pos int
	size       float32 // across the flow
	up, down   []*mzElkV
	x          float32
}

func (v *mzElkV) dummy() bool { return v.n == nil }

// mzElkPlace reorders layers with the dummies of long edges, places every
// node across the flow by Brandes-Köpf, stores each edge's route and
// returns the new extent across the flow.
func mzElkPlace(f *merFlow, layers [][]*merNode, horiz, flip bool, spanAcross float32) float32 {
	if len(layers) == 0 {
		return spanAcross
	}
	across := func(n *merNode) float32 {
		if horiz {
			return n.h
		}
		return n.w
	}
	vs := map[*merNode]*mzElkV{}
	L := make([][]*mzElkV, len(layers))
	for i, ls := range layers {
		for _, n := range ls {
			v := &mzElkV{n: n, layer: i, size: across(n)}
			vs[n] = v
			L[i] = append(L[i], v)
		}
	}
	// Long edges (and reversed back edges) through dummies.
	chains := map[*merEdge][]*mzElkV{}
	for _, e := range f.edges {
		a, b := vs[e.from], vs[e.to]
		if a == nil || b == nil || a.layer == b.layer {
			continue
		}
		if a.layer > b.layer {
			a, b = b, a
		}
		chain := []*mzElkV{a}
		for l := a.layer + 1; l < b.layer; l++ {
			d := &mzElkV{layer: l}
			L[l] = append(L[l], d)
			chain = append(chain, d)
		}
		chain = append(chain, b)
		for i := 0; i+1 < len(chain); i++ {
			chain[i].down = append(chain[i].down, chain[i+1])
			chain[i+1].up = append(chain[i+1].up, chain[i])
		}
		chains[e] = chain
	}
	// Dummies start after the layer's nodes, in edge order, as ELK's
	// considerModelOrder keeps them; the sweeps move them only to cross
	// fewer edges.
	mzElkIndex(L)
	mzElkOrder(L)
	mzElkBK(L)
	// Normalise to start at 0.
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, ls := range L {
		for _, v := range ls {
			lo = min(lo, v.x-v.size/2)
			hi = max(hi, v.x+v.size/2)
		}
	}
	for _, ls := range L {
		for _, v := range ls {
			v.x -= lo
			if v.n == nil {
				continue
			}
			if horiz {
				v.n.y = v.x
			} else {
				v.n.x = v.x
			}
		}
	}
	mzElkRoutes(f, L, chains, horiz, flip)
	if mzElkTrace != nil {
		mzElkTrace(f)
	}
	return hi - lo
}

// mzElkTrace, when set (by tests), sees each placed flowchart.
var mzElkTrace func(f *merFlow)

func mzElkIndex(L [][]*mzElkV) {
	for i, ls := range L {
		for k, v := range ls {
			v.layer, v.pos = i, k
		}
	}
}

// mzElkBary is the mean position of vs, or false for none.
func mzElkBary(vs []*mzElkV) (float32, bool) {
	if len(vs) == 0 {
		return 0, false
	}
	var s float32
	for _, u := range vs {
		s += float32(u.pos)
	}
	return s / float32(len(vs)), true
}

// mzElkSortBy reorders a layer by key, a node without one keeping its
// place; ties keep the current (model) order.
func mzElkSortBy(ls []*mzElkV, key func(v *mzElkV) (float32, bool)) {
	keys := make(map[*mzElkV]float32, len(ls))
	for i, v := range ls {
		k, ok := key(v)
		if !ok {
			k = float32(i)
		}
		keys[v] = k
	}
	sort.SliceStable(ls, func(a, b int) bool { return keys[ls[a]] < keys[ls[b]] })
	for i, v := range ls {
		v.pos = i
	}
}

// mzElkCrossings counts the crossings between every pair of layers.
func mzElkCrossings(L [][]*mzElkV) int {
	n := 0
	for l := 0; l+1 < len(L); l++ {
		var es [][2]int
		for _, v := range L[l] {
			for _, w := range v.down {
				es = append(es, [2]int{v.pos, w.pos})
			}
		}
		for i := range es {
			for j := i + 1; j < len(es); j++ {
				if (es[i][0]-es[j][0])*(es[i][1]-es[j][1]) < 0 {
					n++
				}
			}
		}
	}
	return n
}

// mzElkOrder sweeps down and up by barycenters, keeping the order with
// the fewest crossings (the first one on a tie: the model order).
func mzElkOrder(L [][]*mzElkV) {
	snap := func() [][]*mzElkV {
		s := make([][]*mzElkV, len(L))
		for i := range L {
			s[i] = append([]*mzElkV(nil), L[i]...)
		}
		return s
	}
	best, bestN := snap(), mzElkCrossings(L)
	for it := 0; it < 8 && bestN > 0; it++ {
		if it%2 == 0 {
			for l := 1; l < len(L); l++ {
				mzElkSortBy(L[l], func(v *mzElkV) (float32, bool) { return mzElkBary(v.up) })
			}
		} else {
			for l := len(L) - 2; l >= 0; l-- {
				mzElkSortBy(L[l], func(v *mzElkV) (float32, bool) { return mzElkBary(v.down) })
			}
		}
		if n := mzElkCrossings(L); n < bestN {
			best, bestN = snap(), n
		}
	}
	for i := range L {
		L[i] = best[i]
	}
	mzElkIndex(L)
}

// mzElkSep is the centre distance a and b (a before b) keep.
func mzElkSep(a, b *mzElkV) float32 {
	gap := float32(mzElkNodeNode)
	switch {
	case a.dummy() && b.dummy():
		gap = mzElkEdgeEdge
	case a.dummy() || b.dummy():
		gap = mzElkEdgeNode
	}
	return (a.size+b.size)/2 + gap
}

// mzElkBK places L across the flow: Brandes-Köpf's four alignments
// (up/down x left/right), balanced as ELK's BALANCED does.
func mzElkBK(L [][]*mzElkV) {
	var xs [4]map[*mzElkV]float32
	for d := 0; d < 4; d++ {
		down, left := d < 2, d%2 == 0
		// Orient: the layers in sweep order, each in sweep order.
		O := make([][]*mzElkV, len(L))
		for i := range L {
			src := L[i]
			if !down {
				src = L[len(L)-1-i]
			}
			ls := append([]*mzElkV(nil), src...)
			if !left {
				for a, b := 0, len(ls)-1; a < b; a, b = a+1, b-1 {
					ls[a], ls[b] = ls[b], ls[a]
				}
			}
			O[i] = ls
		}
		xs[d] = mzElkBKOne(O, down, left)
	}
	// Align to the narrowest: left layouts by their left side, right
	// layouts by their right side.
	type ext struct{ lo, hi float32 }
	var ex [4]ext
	small := 0
	for d := 0; d < 4; d++ {
		ex[d] = ext{float32(math.Inf(1)), float32(math.Inf(-1))}
		for v, x := range xs[d] {
			ex[d].lo = min(ex[d].lo, x-v.size/2)
			ex[d].hi = max(ex[d].hi, x+v.size/2)
		}
		if ex[d].hi-ex[d].lo < ex[small].hi-ex[small].lo {
			small = d
		}
	}
	for d := 0; d < 4; d++ {
		shift := ex[small].lo - ex[d].lo
		if d%2 == 1 {
			shift = ex[small].hi - ex[d].hi
		}
		for v := range xs[d] {
			xs[d][v] += shift
		}
	}
	for _, ls := range L {
		for _, v := range ls {
			c := []float32{xs[0][v], xs[1][v], xs[2][v], xs[3][v]}
			sort.Slice(c, func(a, b int) bool { return c[a] < c[b] })
			v.x = (c[1] + c[2]) / 2
		}
	}
	// Balancing can bring neighbours closer than they may be.
	for _, ls := range L {
		for k := 1; k < len(ls); k++ {
			if need := ls[k-1].x + mzElkSep(ls[k-1], ls[k]); ls[k].x < need {
				ls[k].x = need
			}
		}
	}
}

// mzElkBKOne is one alignment over O, already oriented: neighbours come
// from the previous layer, positions run left to right. A right-to-left
// pass returns mirrored coordinates.
func mzElkBKOne(O [][]*mzElkV, down, left bool) map[*mzElkV]float32 {
	pos := map[*mzElkV]int{}
	for _, ls := range O {
		for k, v := range ls {
			pos[v] = k
		}
	}
	prev := func(v *mzElkV) []*mzElkV {
		var ns []*mzElkV
		if down {
			ns = append(ns, v.up...)
		} else {
			ns = append(ns, v.down...)
		}
		sort.SliceStable(ns, func(a, b int) bool { return pos[ns[a]] < pos[ns[b]] })
		return ns
	}
	// Type 1 conflicts: a non-inner segment crossing an inner one (between
	// two dummies) gives way.
	marked := map[[2]*mzElkV]bool{}
	for i := 1; i+1 < len(O); i++ {
		next := O[i+1]
		k0, l := 0, 0
		for l1, v := range next {
			var inner *mzElkV
			if v.dummy() {
				for _, u := range prev(v) {
					if u.dummy() {
						inner = u
					}
				}
			}
			if l1 == len(next)-1 || inner != nil {
				k1 := len(O[i]) - 1
				if inner != nil {
					k1 = pos[inner]
				}
				for ; l <= l1; l++ {
					w := next[l]
					for _, u := range prev(w) {
						if pos[u] < k0 || pos[u] > k1 {
							if !(u.dummy() && w.dummy()) {
								marked[[2]*mzElkV{u, w}] = true
							}
						}
					}
				}
				k0 = k1
			}
		}
	}
	// Vertical alignment to the median neighbours.
	root := map[*mzElkV]*mzElkV{}
	align := map[*mzElkV]*mzElkV{}
	for _, ls := range O {
		for _, v := range ls {
			root[v], align[v] = v, v
		}
	}
	for i := 1; i < len(O); i++ {
		r := -1
		for _, v := range O[i] {
			ns := prev(v)
			d := len(ns)
			if d == 0 {
				continue
			}
			for _, m := range []int{(d - 1) / 2, d / 2} {
				if align[v] != v {
					break
				}
				u := ns[m]
				if !marked[[2]*mzElkV{u, v}] && r < pos[u] {
					align[u] = v
					root[v] = root[u]
					align[v] = root[v]
					r = pos[u]
				}
			}
		}
	}
	// Horizontal compaction.
	sink := map[*mzElkV]*mzElkV{}
	shift := map[*mzElkV]float32{}
	x := map[*mzElkV]float32{}
	placed := map[*mzElkV]bool{}
	inf := float32(math.Inf(1))
	for _, ls := range O {
		for _, v := range ls {
			sink[v], shift[v] = v, inf
		}
	}
	layerOf := map[*mzElkV]int{}
	for i, ls := range O {
		for _, v := range ls {
			layerOf[v] = i
		}
	}
	var place func(v *mzElkV)
	place = func(v *mzElkV) {
		if placed[v] {
			return
		}
		placed[v] = true
		x[v] = 0
		w := v
		for {
			if p := pos[w]; p > 0 {
				pw := O[layerOf[w]][p-1]
				u := root[pw]
				place(u)
				if sink[v] == v {
					sink[v] = sink[u]
				}
				sep := mzElkSep(pw, w)
				if sink[v] != sink[u] {
					shift[sink[u]] = min(shift[sink[u]], x[v]-x[u]-sep)
				} else {
					x[v] = max(x[v], x[u]+sep)
				}
			}
			w = align[w]
			if w == v {
				break
			}
		}
	}
	for _, ls := range O {
		for _, v := range ls {
			if root[v] == v {
				place(v)
			}
		}
	}
	out := map[*mzElkV]float32{}
	for _, ls := range O {
		for _, v := range ls {
			xv := x[root[v]]
			if s := shift[sink[root[v]]]; s < inf {
				xv += s
			}
			if !left {
				xv = -xv
			}
			out[v] = xv
		}
	}
	return out
}

// mzElkRoutes stores each edge's path. A source's forward edges, or
// failing that a target's, that are all unlabelled and of one style
// share a trunk (bundleEdgePaths): out of the side's centre, across
// halfway to the nearest (farthest) end. Other edges leave and enter by
// ports spread evenly along the side and bend halfway between layers,
// through their dummies.
func mzElkRoutes(f *merFlow, L [][]*mzElkV, chains map[*merEdge][]*mzElkV, horiz, flip bool) {
	along := func(n *merNode) (c, half float32) {
		if horiz {
			return n.x, n.w / 2
		}
		return n.y, n.h / 2
	}
	cross := func(n *merNode) float32 {
		if horiz {
			return n.y
		}
		return n.x
	}
	// Each layer's extent along the flow.
	top := make([]float32, len(L))
	bot := make([]float32, len(L))
	var span float32
	for i, ls := range L {
		top[i], bot[i] = float32(math.Inf(1)), float32(math.Inf(-1))
		for _, v := range ls {
			if v.n == nil {
				continue
			}
			c, h := along(v.n)
			top[i] = min(top[i], c-h)
			bot[i] = max(bot[i], c+h)
		}
		span = max(span, bot[i])
	}
	mid := func(l int) float32 { return (bot[l] + top[l+1]) / 2 } // the gap below layer l
	labelled := func(e *merEdge) bool {
		return e.hasLabel || e.from.shape == "azlabel" || e.to.shape == "azlabel" ||
			len(e.from.shape) > 8 && e.from.shape[:8] == "azlabel-" || len(e.to.shape) > 8 && e.to.shape[:8] == "azlabel-"
	}
	style := func(e *merEdge) int {
		s := 0
		if e.dotted {
			s |= 1
		}
		if e.thick {
			s |= 2
		}
		return s
	}
	fwd := func(e *merEdge) bool { return chains[e] != nil && e.to.layer > e.from.layer }
	route := func(e *merEdge, pts []float32) {
		e.mz = &mzElkRoute{pts: pts, horiz: horiz, flip: flip, span: span}
	}
	// Fan-out, then fan-in, trunks.
	done := map[*merEdge]bool{}
	bundle := func(key func(e *merEdge) *merNode, out bool) {
		groups := map[*merNode][]*merEdge{}
		var order []*merNode
		for _, e := range f.edges {
			if e.from == e.to || done[e] || chains[e] == nil {
				continue
			}
			k := key(e)
			if groups[k] == nil {
				order = append(order, k)
			}
			groups[k] = append(groups[k], e)
		}
		for _, k := range order {
			g := groups[k]
			if len(g) < 2 {
				continue
			}
			ok := true
			for _, e := range g {
				ok = ok && !labelled(e) && style(e) == style(g[0])
			}
			if !ok {
				continue
			}
			var fw []*merEdge
			for _, e := range g {
				if fwd(e) {
					fw = append(fw, e)
				}
			}
			if len(fw) < 2 {
				continue
			}
			kc, kh := along(k)
			if out {
				exit := kc + kh
				near := float32(math.Inf(1))
				for _, e := range fw {
					c, h := along(e.to)
					near = min(near, c-h)
				}
				j := exit + (near-exit)/2
				for _, e := range fw {
					c, h := along(e.to)
					route(e, []float32{exit, cross(k), j, cross(k), j, cross(e.to), c - h, cross(e.to)})
					done[e] = true
				}
			} else {
				entry := kc - kh
				far := float32(math.Inf(-1))
				for _, e := range fw {
					c, h := along(e.from)
					far = max(far, c+h)
				}
				j := far + (entry-far)/2
				for _, e := range fw {
					c, h := along(e.from)
					route(e, []float32{c + h, cross(e.from), j, cross(e.from), j, cross(k), entry, cross(k)})
				}
			}
		}
	}
	bundle(func(e *merEdge) *merNode { return e.from }, true)
	bundle(func(e *merEdge) *merNode { return e.to }, false)
	// Ports: the edges on each side of a node, ordered by where they go.
	type side struct {
		n     *merNode
		lower bool // the side facing later layers
	}
	ports := map[side][]*merEdge{}
	other := map[side]map[*merEdge]float32{}
	for _, e := range f.edges {
		ch := chains[e]
		if ch == nil || e.mz != nil {
			continue
		}
		hi, lo := ch[0], ch[len(ch)-1] // the upper and lower ends
		sh, sl := side{hi.n, true}, side{lo.n, false}
		ports[sh] = append(ports[sh], e)
		ports[sl] = append(ports[sl], e)
		if other[sh] == nil {
			other[sh] = map[*merEdge]float32{}
		}
		if other[sl] == nil {
			other[sl] = map[*merEdge]float32{}
		}
		other[sh][e] = ch[1].x
		other[sl][e] = ch[len(ch)-2].x
	}
	portAt := map[side]map[*merEdge]float32{}
	for s, es := range ports {
		sort.SliceStable(es, func(a, b int) bool { return other[s][es[a]] < other[s][es[b]] })
		w := s.n.w
		if horiz {
			w = s.n.h
		}
		m := map[*merEdge]float32{}
		for i, e := range es {
			m[e] = cross(s.n) - w/2 + w*float32(i+1)/float32(len(es)+1)
		}
		portAt[s] = m
	}
	// The side's boundary at an offset from its centre.
	edge := func(n *merNode, at float32, lower bool) float32 {
		c, h := along(n)
		w := n.w
		if horiz {
			w = n.h
		}
		dx := float32(math.Abs(float64(at - cross(n))))
		switch n.shape {
		case "diamond":
			h *= max(0, 1-2*dx/w)
		case "circle":
			h = float32(math.Sqrt(float64(max(0, h*h-dx*dx))))
		}
		if lower {
			return c + h
		}
		return c - h
	}
	for _, e := range f.edges {
		ch := chains[e]
		if ch == nil || e.mz != nil {
			continue
		}
		hi, lo := ch[0], ch[len(ch)-1]
		p0 := portAt[side{hi.n, true}][e]
		p1 := portAt[side{lo.n, false}][e]
		pts := []float32{edge(hi.n, p0, true), p0}
		at := p0
		for i := 1; i < len(ch); i++ {
			next := ch[i].x
			if i == len(ch)-1 {
				next = p1
			}
			j := mid(ch[i-1].layer)
			pts = append(pts, j, at, j, next)
			at = next
		}
		pts = append(pts, edge(lo.n, p1, false), p1)
		if e.from != hi.n { // a back edge: drawn from its source
			for a, b := 0, len(pts)-2; a < b; a, b = a+2, b-2 {
				pts[a], pts[a+1], pts[b], pts[b+1] = pts[b], pts[b+1], pts[a], pts[a+1]
			}
		}
		route(e, pts)
	}
}

// mzElkPts is e's stored route as merDrawEdge's points (x, y pairs,
// flipped and padded as the nodes are), or nil.
func mzElkPts(e *merEdge) []float32 {
	r := e.mz
	if r == nil {
		return nil
	}
	out := make([]float32, len(r.pts))
	for i := 0; i+1 < len(r.pts); i += 2 {
		al, ac := r.pts[i], r.pts[i+1]
		if r.flip {
			al = r.span - al
		}
		al += mzElkPad
		ac += mzElkPad
		if r.horiz {
			out[i], out[i+1] = al, ac
		} else {
			out[i], out[i+1] = ac, al
		}
	}
	return out
}
