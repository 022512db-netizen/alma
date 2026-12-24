package scene

import (
	"image"
	"math"
	"slices"
)

// A Differ finds where the successive scenes of a window differ, so that a
// renderer redraws only there: a blinking caret, a ticking clock or a
// button under the pointer redraws only itself.
//
// It compares the operations of two scenes from both ends, and pairs those
// between when some came or went (align), so a change in
// the middle of the display list damages the boxes of the operations that
// changed, clipped as they draw, where they drew before and where they
// draw now. Glyphs whose pixels changed in an atlas, and images whose
// pixels changed, count as changed.
type Differ struct {
	// Reach is how far, in pixels, a renderer draws beyond the geometry of
	// an operation: its antialiased edge, a pixel for the CPU's. Three more
	// are added under a transform, whose quads the GPU's renderers grow by
	// a pixel or two.
	Reach float32
	// Wide compares the colors outside the sRGB gamut (Scene.Wide) too, for
	// a renderer that draws them; others draw their nearest sRGB colors,
	// which the operations hold.
	Wide bool

	// valid tells that the last scene, of w×h pixels, is remembered to
	// compare the next with.
	valid   bool
	w, h    int
	clear   Color
	text    TextParams
	ops     []Op
	glyphs  []Glyph
	stops   []Stop
	effects []EffectOp
	wide    []WideColors
	words   []uint32
	// bounds is where each operation of the last scene drew, next where
	// those of the scene Diff was given draw; versions has the versions of
	// the last scene's images, seen those of the images its effects read.
	bounds, next []image.Rectangle
	// encloses and encloses2 tell, for each clip of the last scene and of
	// the one Diff was given, that it holds an op drawn under a transform
	// (see opBounds).
	encloses, encloses2 []bool
	pushes              []int
	// inside and inside2 are, for each op of the last scene and of the one
	// Diff was given, the clip around it, that which it pops for an
	// OpPopClip, and -1 for none.
	inside, inside2 []int32
	versions        []uint64
	seen            [][len(EffectOp{}.Images)]uint64
	mask, color     atlasMark
	damage          []image.Rectangle
	clips           []image.Rectangle
	// rings and ring are scratch: the ops of which only the borders
	// changed, and the damage with one of them (addRing).
	rings []int
	ring  []image.Rectangle
	// pre and suf are how many ops the scenes Diff compared last share at
	// their starts and ends, n and m how many each has (see Match).
	pre, suf, n, m int
	// match is, when they have different numbers of ops, the op of the last
	// scene that each of the ones between those stands for, or -1 (align).
	match []int32
}

// atlasMark is the state of an atlas a scene drew from.
type atlasMark struct {
	atlas        *Atlas
	gen, version uint64
}

// changes returns the rectangles of a that changed since the mark, or
// false when everything may have.
func (m *atlasMark) changes(a *Atlas) ([]image.Rectangle, bool) {
	if a == nil || m.atlas == nil {
		return nil, a == m.atlas
	}
	if a != m.atlas {
		return nil, false
	}
	rects, full := a.Changes(m.gen, m.version)
	return rects, !full
}

func (m *atlasMark) set(a *Atlas) {
	m.atlas = a
	if a != nil {
		m.gen, m.version = a.Generation(), a.Version()
	}
}

// Invalidate makes the next Diff find that everything changed.
func (d *Differ) Invalidate() { d.valid = false }

// Diff compares s with the last scene Remember kept, and returns the
// rectangles where they differ, at most eight, apart from each other, or
// false when everything may have: none is kept, s is of another size, or
// starts with another color, or its atlases were reset. It finds where
// each operation of s draws as it goes (Bounds). The rectangles are valid
// until the next Diff.
func (d *Differ) Diff(s *Scene) ([]image.Rectangle, bool) {
	d.next = d.opBounds(s, d.next[:0])
	d.pre, d.suf, d.n, d.m, d.match = 0, 0, 0, len(s.Ops), d.match[:0]
	if !d.valid || s.Width != d.w || s.Height != d.h || s.Clear != d.clear || s.Text != d.text {
		return nil, false
	}
	maskRects, ok := d.mask.changes(s.MaskAtlas)
	if !ok {
		return nil, false
	}
	colorRects, ok := d.color.changes(s.ColorAtlas)
	if !ok {
		return nil, false
	}
	same := func(i, j int) bool { return d.same(i, s, j, maskRects, colorRects) }
	n, m := len(d.ops), len(s.Ops)
	pre := 0
	for pre < n && pre < m && same(pre, pre) {
		pre++
	}
	suf := 0
	for suf < n-pre && suf < m-pre && same(n-1-suf, m-1-suf) {
		suf++
	}
	d.pre, d.suf, d.n, d.m = pre, suf, n, m
	d.damage = d.damage[:0]
	if n == m {
		rings := d.rings[:0]
		for k := pre; k < n-suf; k++ {
			if !d.within(k, k) || !same(k, k) {
				if d.within(k, k) && d.borderOnly(k, s) {
					rings = append(rings, k)
					continue
				}
				d.damage = addRect(d.damage, d.bounds[k])
				d.damage = addRect(d.damage, d.next[k])
			}
		}
		for _, k := range rings {
			d.damage = d.addRing(d.damage, k, s)
		}
		d.rings = rings
	} else {
		d.align(same)
	}
	// An op the scenes share at their ends may have been in another clip.
	for k := suf; k > 0; k-- {
		if i, j := n-k, m-k; !d.within(i, j) {
			d.damage = addRect(d.damage, d.bounds[i])
			d.damage = addRect(d.damage, d.next[j])
		}
	}
	return d.damage, true
}

// within reports whether op i of the last scene is in the clip that the
// one around op j of the scene Diff was given stands for, or both are in
// none.
func (d *Differ) within(i, j int) bool {
	a, b := d.inside[i], d.inside2[j]
	if a < 0 || b < 0 {
		return a == b
	}
	was, ok := d.Match(int(b))
	return ok && was == int(a)
}

// Ops that come or go shift the ones after them. alignGap is how many ops
// may have changed in one place for align to find where the scenes go on
// alike, and alignTries how many pairs of ops it compares to, in all.
const (
	alignGap   = 48
	alignTries = 8 << 10
)

// align pairs the ops between those the scenes share at their starts and
// ends, in order, when there are more in one than in the other, and
// damages where the ones without a pair draw. One op more in a sidebar
// would otherwise damage all that is drawn after it, up to where another
// changed: most of a window.
//
// The ops of a pair draw the same within clips that are pairs too, and
// the pairs are in the same order in both scenes, so that a pixel none of
// the others touch is drawn alike.
func (d *Differ) align(same func(i, j int) bool) {
	n, m := d.n-d.suf, d.m-d.suf
	d.match = slices.Grow(d.match[:0], m-d.pre)[:m-d.pre]
	for k := range d.match {
		d.match[k] = -1
	}
	pair := func(i, j int) bool { return d.within(i, j) && same(i, j) }
	i, j, tries := d.pre, d.pre, alignTries
	// next moves i and j to the nearest pair after them. What only ends a
	// clip is like every other end of one, and tells nothing.
	next := func() bool {
		for gap := 1; gap <= alignGap; gap++ {
			for a := 0; a <= gap; a++ {
				x, y := i+a, j+gap-a
				if x >= n || y >= m || d.ops[x].Kind == OpPopClip {
					continue
				}
				if tries--; tries < 0 {
					return false
				}
				if pair(x, y) {
					i, j = x, y
					return true
				}
			}
		}
		return false
	}
	for i < n && j < m {
		if !pair(i, j) {
			x, y := i, j
			ok := next()
			if !ok {
				i, j = n, m
			}
			for ; x < i; x++ {
				d.damage = addRect(d.damage, d.bounds[x])
			}
			for ; y < j; y++ {
				d.damage = addRect(d.damage, d.next[y])
			}
			if !ok {
				return
			}
		}
		d.match[j-d.pre] = int32(i)
		i, j = i+1, j+1
	}
	for ; i < n; i++ {
		d.damage = addRect(d.damage, d.bounds[i])
	}
	for ; j < m; j++ {
		d.damage = addRect(d.damage, d.next[j])
	}
}

// Match returns the op of the last scene that op j of the scene Diff was
// given last stands for, and false for none: the ops that Diff found the
// same, and, when the scenes have as many, those it compared as changed,
// whose places are in the damage already.
// A renderer drawing an op that Match finds differently from the last
// frame (with another pipeline, say) damages its bounds.
func (d *Differ) Match(j int) (int, bool) {
	switch {
	case j < d.pre:
		return j, true
	case j >= d.m-d.suf && j < d.m:
		return j - d.m + d.n, true
	case d.n == d.m && j < d.m:
		return j, true
	case d.n != d.m && j-d.pre < len(d.match) && d.match[j-d.pre] >= 0:
		return int(d.match[j-d.pre]), true
	}
	return 0, false
}

// Bounds returns where each operation of the scene Diff was given last
// draws, within the clips around it.
func (d *Differ) Bounds() []image.Rectangle { return d.next }

// BackdropRects returns the combined backdrop+op bounds for every backdrop
// effect in s, using the current d.next bounds computed by Diff (before
// Remember is called). Used by async presenters (e.g. Metal's stash/finishPending)
// to expand partial damage against backdrops without forcing a full-frame redraw.
func (d *Differ) BackdropRects(s *Scene) []image.Rectangle {
	if len(s.Effects) == 0 {
		return nil
	}
	var needs []image.Rectangle
	for i := range s.Ops {
		op := &s.Ops[i]
		if op.Kind != OpEffect || int(op.Start) >= len(s.Effects) || i >= len(d.next) || d.next[i].Empty() {
			continue
		}
		fx := &s.Effects[op.Start]
		if fx.Effect == nil || !fx.Effect.Backdrop {
			continue
		}
		need := s.BackdropOf(op.Transform.Bounds(op.Rect), fx.Blur, s.Width, s.Height).Area.Union(d.next[i])
		needs = append(needs, need)
	}
	return needs
}

// ExpandBackdrops expands damage with any backdrop need rectangle it overlaps
// (transitively) and merges overlapping rectangles so every affected backdrop
// is redrawn cleanly while unaffected regions stay partial.
func ExpandBackdrops(needs, damage []image.Rectangle) []image.Rectangle {
	if len(needs) == 0 || len(damage) == 0 {
		return damage
	}
	for changed := true; changed; {
		changed = false
		for _, need := range needs {
			for _, r := range damage {
				if r.Overlaps(need) && !need.In(r) {
					damage = addRect(damage, need)
					changed = true
					break
				}
			}
		}
		// Rectangles that overlap become one.
		for i := 0; i < len(damage); i++ {
			for j := i + 1; j < len(damage); j++ {
				if damage[i].Overlaps(damage[j]) {
					damage[i] = damage[i].Union(damage[j])
					damage = append(damage[:j], damage[j+1:]...)
					changed = true
					j = i
				}
			}
		}
	}
	return damage
}

// AddBackdrops adds to damage, rectangles to redraw in s after Diff, the
// effects of s that read their backdrops it meets, with those backdrops,
// and returns it: an effect reads its backdrop after drawing the
// operations before it within the area drawn, which must hold all of it
// for the backdrop to hold none of what the frame drew before. So the
// damage becomes rectangles apart from each other.
func (d *Differ) AddBackdrops(s *Scene, damage []image.Rectangle) []image.Rectangle {
	if len(s.Effects) == 0 || len(damage) == 0 {
		return damage
	}
	return ExpandBackdrops(d.BackdropRects(s), damage)
}

// same reports whether operation i of the last scene draws what operation
// j of s does.
func (d *Differ) same(i int, s *Scene, j int, maskRects, colorRects []image.Rectangle) bool {
	if d.ops[i].Kind != s.Ops[j].Kind {
		return false
	}
	a, b := d.ops[i], s.Ops[j]
	// Glyphs and effects are compared by what Start and End point at.
	sa, sb := a.Start, b.Start
	ga, gb := d.glyphs[:0], s.Glyphs[:0]
	if a.Kind == OpGlyphs && b.Kind == OpGlyphs {
		ga, gb = d.glyphs[a.Start:a.End], s.Glyphs[b.Start:b.End]
	} else if a.Kind == OpEffect && b.Kind == OpEffect && int(sa) < len(d.effects) && int(sb) < len(s.Effects) {
		// A shader's effect filling mask glyphs.
		x, y := d.effects[sa].Glyphs, s.Effects[sb].Glyphs
		ga, gb = d.glyphs[x[0]:x[1]], s.Glyphs[y[0]:y[1]]
	}
	a.Start, a.End, b.Start, b.End = 0, 0, 0, 0
	if a.Kind == OpPushClip && d.encloses[i] != d.encloses2[j] {
		return false
	}
	// Gradients' stops are compared by what Stops point at.
	if !sameStops(d.stops, a.Stops, s.Stops, b.Stops) {
		return false
	}
	a.Stops, b.Stops = [2]int32{}, [2]int32{}
	// The colors outside the sRGB gamut are compared by what Wide points
	// at in each scene's own table.
	wa, wb := a.Wide, b.Wide
	a.Wide, b.Wide = 0, 0
	if a != b || !d.sameWide(wa, s, wb) {
		return false
	}
	if !d.sameGlyphs(ga, s, gb, maskRects, colorRects) {
		return false
	}
	switch b.Kind {
	case OpImage:
		if b.Image != nil && b.Image.Version() != d.versions[i] {
			return false
		}
	case OpEffect:
		if int(sa) >= len(d.effects) || int(sb) >= len(s.Effects) || !d.effects[sa].Same(&s.Effects[sb]) {
			return false
		}
		for k, img := range s.Effects[sb].Images {
			if img != nil && img.Version() != d.seen[sa][k] {
				return false
			}
		}
	}
	return true
}

// sameWide reports whether the colors outside the sRGB gamut that wa
// points at in the last scene are those wb does in s, when they are drawn.
func (d *Differ) sameWide(wa uint16, s *Scene, wb uint16) bool {
	if !d.Wide || wa == 0 && wb == 0 {
		return true
	}
	if wa == 0 || wb == 0 || int(wa) > len(d.wide) || int(wb) > len(s.Wide) {
		return false
	}
	return d.wide[wa-1] == s.Wide[wb-1]
}

// sameStops reports whether stops sa[a[0]:a[1]] of the last scene are
// those sb[b[0]:b[1]] of the new one.
func sameStops(sa []Stop, a [2]int32, sb []Stop, b [2]int32) bool {
	if a[1]-a[0] != b[1]-b[0] {
		return false
	}
	if a[1] <= a[0] {
		return true
	}
	if int(a[1]) > len(sa) || int(b[1]) > len(sb) || a[0] < 0 || b[0] < 0 {
		return false
	}
	for i := range a[1] - a[0] {
		if sa[a[0]+i] != sb[b[0]+i] {
			return false
		}
	}
	return true
}

// sameGlyphs reports whether glyphs ga of the last scene draw what gb of
// s do, none of them in an area of the atlases that changed.
func (d *Differ) sameGlyphs(ga []Glyph, s *Scene, gb []Glyph, maskRects, colorRects []image.Rectangle) bool {
	if len(ga) != len(gb) {
		return false
	}
	for k := range gb {
		g := &gb[k]
		if x := ga[k]; x != *g {
			wa := x.Wide
			x.Wide = g.Wide
			if x != *g || !d.sameWide(wa, s, g.Wide) {
				return false
			}
		} else if d.Wide && g.Wide != 0 && !d.sameWide(g.Wide, s, g.Wide) {
			return false
		}
		rects := maskRects
		if g.Colored {
			rects = colorRects
		}
		at := image.Rect(int(g.U), int(g.V), int(g.U)+int(g.UW), int(g.V)+int(g.VH))
		for _, c := range rects {
			if c.Overlaps(at) {
				return false
			}
		}
	}
	return true
}

// borderOnly reports whether op k of the last scene and that of s, which
// differ, are the same box filled the same, but for the color or the
// gradient of its border: a light going around a field, a focus ring
// fading in.
func (d *Differ) borderOnly(k int, s *Scene) bool {
	a, b := d.ops[k], s.Ops[k]
	if a.Kind != OpFill || b.Kind != OpFill || a.Transform.Set || a.Wide != 0 || b.Wide != 0 || !HasBorder(b.Border) {
		return false
	}
	a.BorderColor = b.BorderColor
	if a.BorderPaint && b.BorderPaint {
		// The gradient paints only the border, plain Color the inside.
		a.Paint, a.Color2, a.Gradient, a.Stops = b.Paint, b.Color2, b.Gradient, b.Stops
	} else if !sameStops(d.stops, a.Stops, s.Stops, b.Stops) {
		return false
	} else {
		a.Stops = b.Stops
	}
	return a == b
}

// addRing adds to damage the border of op k of s, a box of which only that
// changed: its left and right sides with the corners, and its top and
// bottom between them, as far as a light going around it reaches (litArc),
// or the whole box when that is not much more. Damage in the box (a caret
// in the field) stays apart from the sides it doesn't meet.
func (d *Differ) addRing(damage []image.Rectangle, k int, s *Scene) []image.Rectangle {
	op, all := &s.Ops[k], d.bounds[k].Union(d.next[k])
	// A continuous corner's curve leaves the sides contExtent of its
	// radius from it.
	corner := max(op.Radii[0], op.Radii[1], op.Radii[2], op.Radii[3])
	if op.Continuous {
		corner *= 1.53
	}
	border := max(op.Border[0], op.Border[1], op.Border[2], op.Border[3])
	// The pixels wholly within the border, which it draws nothing of.
	x, y := border+corner+d.Reach, border+d.Reach
	in := image.Rect(int(math.Ceil(float64(op.Rect.X+x))), int(math.Ceil(float64(op.Rect.Y+y))),
		int(math.Floor(float64(op.Rect.X+op.Rect.W-x))), int(math.Floor(float64(op.Rect.Y+op.Rect.H-y)))).Intersect(all)
	if op.Rect.W <= 2*x || op.Rect.H <= 2*y || in.Empty() {
		return addRect(damage, all)
	}
	lit, some := d.litArc(k, s)
	d.ring = append(d.ring[:0], damage...)
	add := func(r image.Rectangle) image.Rectangle {
		if some {
			r = lit.within(r)
		}
		for i := 0; i < len(d.ring); i++ {
			if d.ring[i].Overlaps(r) {
				r = r.Union(d.ring[i])
				d.ring = append(d.ring[:i], d.ring[i+1:]...)
				i = -1
			}
		}
		if !r.Empty() {
			d.ring = append(d.ring, r)
		}
		return r
	}
	// The top and bottom lie between the sides, however far what they met
	// took them.
	left := add(image.Rectangle{Min: all.Min, Max: image.Pt(in.Min.X, all.Max.Y)})
	right := add(image.Rectangle{Min: image.Pt(in.Max.X, all.Min.Y), Max: all.Max})
	x0, x1 := in.Min.X, in.Max.X
	if !left.Empty() {
		x0 = max(x0, left.Max.X)
	}
	if !right.Empty() {
		x1 = min(x1, right.Min.X)
	}
	add(image.Rect(x0, all.Min.Y, max(x0, x1), in.Min.Y))
	add(image.Rect(x0, in.Max.Y, max(x0, x1), all.Max.Y))
	pixels := func(rects []image.Rectangle) int {
		n := 0
		for _, r := range rects {
			n += r.Dx() * r.Dy()
		}
		return n
	}
	if len(d.ring) > 8 || pixels(d.ring)*2 > pixels(damage)+all.Dx()*all.Dy() {
		return addRect(damage, all)
	}
	return append(damage[:0], d.ring...)
}

// arc is a part of the plane around (x, y): from an angle, in radians
// clockwise from upwards, on for as many as it spans.
type arc struct{ x, y, from, span float64 }

// litArc returns the arc outside which the border of op k of s, a conic
// gradient, is the one color it was in the last scene, and false when there
// is no such color: a light goes around the box, over a plain border.
func (d *Differ) litArc(k int, s *Scene) (arc, bool) {
	a, b := &d.ops[k], &s.Ops[k]
	if !a.BorderPaint || !b.BorderPaint || a.Paint != b.Paint || b.Paint != PaintConic && b.Paint != PaintConicOklab ||
		a.BorderColor != b.BorderColor || a.Gradient[0] != b.Gradient[0] || a.Gradient[1] != b.Gradient[1] {
		return arc{}, false
	}
	was, ca, ok := litStops(d.stops, a.Stops)
	if !ok {
		return arc{}, false
	}
	now, cb, ok := litStops(s.Stops, b.Stops)
	if !ok || ca != cb {
		return arc{}, false
	}
	turn := func(v float64) float64 { return v - 2*math.Pi*math.Floor(v/(2*math.Pi)) }
	was.from, now.from = turn(was.from+float64(a.Gradient[2])), turn(now.from+float64(b.Gradient[2]))
	// One arc over both, when they meet.
	ahead := turn(now.from - was.from)
	switch behind := 2*math.Pi - ahead; {
	case ahead <= was.span:
		was.span = max(was.span, ahead+now.span)
	case behind <= now.span:
		was.from, was.span = now.from, max(now.span, behind+was.span)
	default:
		return arc{}, false
	}
	// The renderers find a pixel's place around the center in float32.
	const slack = 0.002
	was.from, was.span = was.from-slack, was.span+2*slack
	was.x, was.y = float64(b.Gradient[0]), float64(b.Gradient[1])
	return was, was.span < 2*math.Pi
}

// litStops returns the arc around a conic gradient, from its first angle
// on, that the longest stretch of one color leaves, and that color, and
// false when the stretch is short.
func litStops(stops []Stop, at [2]int32) (arc, Color, bool) {
	if at[0] < 0 || at[1] <= at[0] || int(at[1]) > len(stops) {
		return arc{}, Color{}, false
	}
	stops = stops[at[0]:at[1]]
	n := len(stops)
	// Each stretch runs from one stop to another. That of the last stop's
	// color goes on past the turn's end where the first's is the same.
	end := func(i int) int {
		for i+1 < n && stops[i+1].Color == stops[i].Color {
			i++
		}
		return i
	}
	first := end(0)
	from, to, c := float32(0), stops[first].At, stops[0].Color
	for i := first + 1; i < n; {
		j := end(i)
		f, t := stops[i].At, stops[j].At
		if j == n-1 {
			if t = 1; stops[j].Color == stops[0].Color {
				t += stops[first].At
			}
		}
		if t-f > to-from {
			from, to, c = f, t, stops[i].Color
		}
		i = j + 1
	}
	if to-from < 0.2 || to-from > 1 {
		return arc{}, Color{}, false
	}
	return arc{from: 2 * math.Pi * float64(to), span: 2 * math.Pi * float64(1-(to-from))}, c, true
}

// within returns the pixels of r around those the arc holds.
func (a arc) within(r image.Rectangle) image.Rectangle {
	x0, y0, x1, y1 := float64(r.Min.X)-a.x, float64(r.Min.Y)-a.y, float64(r.Max.X)-a.x, float64(r.Max.Y)-a.y
	if r.Empty() || x0 <= 1 && x1 >= -1 && y0 <= 1 && y1 >= -1 {
		return r
	}
	// What the arc holds of r has corners where r has them, and where the
	// arc's two ends cross r's sides.
	lx, ly, hx, hy := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) { lx, ly, hx, hy = min(lx, x), min(ly, y), max(hx, x), max(hy, y) }
	for _, p := range [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} {
		t := math.Atan2(p[0], -p[1]) - a.from
		if t -= 2 * math.Pi * math.Floor(t/(2*math.Pi)); t <= a.span {
			add(p[0], p[1])
		}
	}
	for _, t := range [2]float64{a.from, a.from + a.span} {
		sin, cos := math.Sincos(t)
		dx, dy := sin, -cos
		for _, x := range [2]float64{x0, x1} {
			if y := x / dx * dy; x*dx > 0 && y >= y0 && y <= y1 {
				add(x, y)
			}
		}
		for _, y := range [2]float64{y0, y1} {
			if x := y / dy * dx; y*dy > 0 && x >= x0 && x <= x1 {
				add(x, y)
			}
		}
	}
	if lx > hx {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(lx+a.x))-1, int(math.Floor(ly+a.y))-1, int(math.Ceil(hx+a.x))+1, int(math.Ceil(hy+a.y))+1).Intersect(r)
}

// maxRects is how many rectangles a frame's damage is told in.
const maxRects = 8

// addRect adds a rectangle to damage, merged with one it touches. Past
// maxRects the two whose union takes in the least besides them merge. One
// rectangle around them all, as this was, drew the whole of a window for
// nine marks turning in it, each the size of a letter (alma patch).
func addRect(damage []image.Rectangle, b image.Rectangle) []image.Rectangle {
	if b.Empty() {
		return damage
	}
	for i, d := range damage {
		if d.Inset(-8).Overlaps(b) {
			damage[i] = d.Union(b)
			return damage
		}
	}
	damage = append(damage, b)
	if len(damage) <= maxRects {
		return damage
	}
	all, sum := damage[0], area(damage[0])
	for _, d := range damage[1:] {
		all, sum = all.Union(d), sum+area(d)
	}
	if 2*sum > area(all) {
		// Most of what is around them changed, as when a page scrolls.
		return append(damage[:0], all)
	}
	mi, mj, least := 0, 1, math.MaxInt
	for i, d := range damage {
		for j := i + 1; j < len(damage); j++ {
			if waste := area(d.Union(damage[j])) - area(d) - area(damage[j]); waste < least {
				mi, mj, least = i, j, waste
			}
		}
	}
	damage[mi] = damage[mi].Union(damage[mj])
	damage[mj] = damage[len(damage)-1]
	return damage[:len(damage)-1]
}

// area returns how many pixels r holds.
func area(r image.Rectangle) int { return r.Dx() * r.Dy() }

// opBounds appends where each operation of s draws, within the clips
// around it.
func (d *Differ) opBounds(s *Scene, out []image.Rectangle) []image.Rectangle {
	clip := image.Rect(0, 0, s.Width, s.Height)
	d.clips, d.pushes = d.clips[:0], d.pushes[:0]
	d.encloses2 = append(d.encloses2[:0], make([]bool, len(s.Ops))...)
	d.inside2 = d.inside2[:0]
	reach := func(m Affine) float32 {
		if m.Set {
			return d.Reach + 3
		}
		return d.Reach
	}
	for i := range s.Ops {
		op := &s.Ops[i]
		in := int32(-1)
		if n := len(d.pushes); n > 0 {
			in = int32(d.pushes[n-1])
		}
		d.inside2 = append(d.inside2, in)
		var b image.Rectangle
		switch op.Kind {
		case OpFill, OpImage, OpEffect, OpHole:
			b = outset(op.Transform.Bounds(op.Rect), reach(op.Transform))
		case OpShadow:
			if op.Inset {
				b = outset(op.Transform.Bounds(op.Cast), reach(op.Transform))
			} else {
				e := 1.5*op.Blur + 1
				box := Rect{X: op.Rect.X - e, Y: op.Rect.Y - e, W: op.Rect.W + 2*e, H: op.Rect.H + 2*e}
				b = outset(op.Transform.Bounds(box), reach(op.Transform))
			}
		case OpGlyphs:
			// The glyphs without transforms of their own as one box, which
			// the op's transform maps, the others each.
			x0, y0, x1, y1 := float32(math.MaxFloat32), float32(math.MaxFloat32), float32(-math.MaxFloat32), float32(-math.MaxFloat32)
			for _, g := range s.Glyphs[op.Start:op.End] {
				// The GPU's renderers draw the bitmap's own size, at a
				// whole pixel.
				w, h := max(g.W, float32(g.UW)), max(g.H, float32(g.VH))
				if !g.Transform.Set {
					x0, y0, x1, y1 = min(x0, g.X), min(y0, g.Y), max(x1, g.X+w), max(y1, g.Y+h)
					continue
				}
				m := op.Transform.Mul(g.Transform)
				b = b.Union(outset(m.Bounds(Rect{X: g.X, Y: g.Y, W: w, H: h}), reach(m)))
			}
			switch {
			case x0 > x1:
			case op.Transform.Set:
				b = b.Union(outset(op.Transform.Bounds(Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}), reach(op.Transform)))
			default:
				b = b.Union(outsetEdges(x0, y0, x1, y1, d.Reach))
			}
		case OpPushClip:
			// A clip that changes changes everything it cuts.
			b = outset(op.Transform.Bounds(op.Rect), reach(op.Transform))
			d.clips = append(d.clips, clip)
			d.pushes = append(d.pushes, i)
			clip = clip.Intersect(b)
		case OpPopClip:
			if len(d.clips) > 0 {
				clip = d.clips[len(d.clips)-1]
				d.clips = d.clips[:len(d.clips)-1]
				d.pushes = d.pushes[:len(d.pushes)-1]
			}
		}
		// The GPU's renderers cut what a clip holds with a mask once an op
		// in it is drawn under a transform, and in the shader otherwise,
		// which differ at its edge by a unit in the last place: a clip
		// that starts or stops holding one changes all it cuts. A clip
		// pushed under a transform is one for the clips around it, not
		// for itself, which it was pushed onto already (as
		// gpu.Builder.markEnclosing has it).
		if op.Kind != OpPopClip && d.moved(s, op) {
			j := len(d.pushes) - 1
			if op.Kind == OpPushClip {
				j--
			}
			for ; j >= 0 && !d.encloses2[d.pushes[j]]; j-- {
				d.encloses2[d.pushes[j]] = true
			}
		}
		out = append(out, b.Intersect(clip))
	}
	return out
}

// outsetEdges returns the pixels the box from x0, y0 to x1, y1 grown by d
// touches.
func outsetEdges(x0, y0, x1, y1, d float32) image.Rectangle {
	return image.Rect(int(math.Floor(float64(x0-d))), int(math.Floor(float64(y0-d))),
		int(math.Ceil(float64(x1+d))), int(math.Ceil(float64(y1+d))))
}

func outset(rc Rect, d float32) image.Rectangle {
	return image.Rect(int(math.Floor(float64(rc.X-d))), int(math.Floor(float64(rc.Y-d))),
		int(math.Ceil(float64(rc.X+rc.W+d))), int(math.Ceil(float64(rc.Y+rc.H+d))))
}

// moved reports whether op of s draws under a transform, which only
// translating draws without (TranslationFolder), but for effects and
// holes.
func (d *Differ) moved(s *Scene, op *Op) bool {
	if op.Kind == OpGlyphs && op.Start >= 0 && op.Start <= op.End && int(op.End) <= len(s.Glyphs) {
		for _, g := range s.Glyphs[op.Start:op.End] {
			if g.Transform.Set {
				return true
			}
		}
	}
	return op.Transform.Set && (!folding() || !folds(s, op))
}

// Remember keeps what Diff needs of s, which Diff was given last, to
// compare the next scene with.
func (d *Differ) Remember(s *Scene) {
	d.valid = true
	d.w, d.h = s.Width, s.Height
	d.clear, d.text = s.Clear, s.Text
	if len(d.ops) > len(s.Ops) {
		clear(d.ops[len(s.Ops):])
	}
	d.ops = append(d.ops[:0], s.Ops...)
	d.glyphs = append(d.glyphs[:0], s.Glyphs...)
	d.stops = append(d.stops[:0], s.Stops...)
	d.wide = d.wide[:0]
	if d.Wide {
		d.wide = append(d.wide, s.Wide...)
	}
	if len(d.effects) > len(s.Effects) {
		clear(d.effects[len(s.Effects):])
	}
	d.effects = append(d.effects[:0], s.Effects...)
	// The uniforms' words, which the scene reuses next frame (Words), kept
	// apart.
	d.words = d.words[:0]
	for i := range d.effects {
		d.words = append(d.words, d.effects[i].Uniforms...)
		d.words = append(d.words, d.effects[i].WideUniforms...)
	}
	at := 0
	for i := range d.effects {
		fx := &d.effects[i]
		n, w := len(fx.Uniforms), len(fx.WideUniforms)
		fx.Uniforms = d.words[at : at+n : at+n]
		if fx.WideUniforms != nil {
			fx.WideUniforms = d.words[at+n : at+n+w : at+n+w]
		}
		at += n + w
	}
	d.seen = slices.Grow(d.seen[:0], len(d.effects))[:len(d.effects)]
	for i := range d.effects {
		for k, img := range d.effects[i].Images {
			d.seen[i][k] = 0
			if img != nil {
				d.seen[i][k] = img.Version()
			}
		}
	}
	d.bounds, d.next = d.next, d.bounds
	d.encloses, d.encloses2 = d.encloses2, d.encloses
	d.inside, d.inside2 = d.inside2, d.inside
	d.versions = d.versions[:0]
	for i := range s.Ops {
		v := uint64(0)
		if img := s.Ops[i].Image; img != nil {
			v = img.Version()
		}
		d.versions = append(d.versions, v)
	}
	d.mask.set(s.MaskAtlas)
	d.color.set(s.ColorAtlas)
}

// Release forgets the last scene and lets go of what it kept.
func (d *Differ) Release() {
	reach, wide := d.Reach, d.Wide
	*d = Differ{Reach: reach, Wide: wide}
}
