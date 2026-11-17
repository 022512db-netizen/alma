package svg

import (
	"io"
	"log"
	"strings"
	"sync"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// Text is drawn as the outlines of its glyphs, which Parse takes from the
// system's fonts (found once, in Go alone, on every platform) and shapes
// with HarfBuzz's rules, falling back to other fonts for what a font
// lacks: the paths are then drawn as any others are.

var fonts struct {
	mu     sync.Mutex
	once   sync.Once
	fm     *fontscan.FontMap
	seg    shaping.Segmenter
	shaper shaping.HarfbuzzShaper
}

// fontMap returns the system's fonts, finding them the first time, or nil
// when there are none. The caller holds fonts.mu.
func fontMap() *fontscan.FontMap {
	fonts.once.Do(func() {
		fm := fontscan.NewFontMap(log.New(io.Discard, "", 0))
		if err := fm.UseSystemFonts(""); err == nil {
			fonts.fm = fm
		}
	})
	return fonts.fm
}

// PrepareFonts finds the system's fonts that text draws in, which the first
// document with text otherwise does as it is parsed. It reports whether
// there are any.
func PrepareFonts() bool {
	fonts.mu.Lock()
	defer fonts.mu.Unlock()
	return fontMap() != nil
}

// textItem is what a text element holds, in order: where its tspans move
// the pen to, and its runs of characters.
type textItem struct {
	st *style
	// A run of characters, or a move of the pen.
	run          bool
	text         string
	x, y         []float64
	dx, dy       []float64
	hasX, hasY   bool
	hasDX, hasDY bool
}

// text compiles a text element into n: a node for each run of characters.
func (c *compiler) text(n *node, e *elem, st *style) {
	var items []textItem
	c.textItems(e, st, &items)
	collapseSpaces(items)
	fonts.mu.Lock()
	defer fonts.mu.Unlock()
	fm := fontMap()
	if fm == nil {
		return
	}
	var pen point
	var chunk []*node
	chunkX, anchor := 0.0, anchorStart
	endChunk := func() {
		shift := 0.0
		switch anchor {
		case anchorMiddle:
			shift = (pen.x - chunkX) / 2
		case anchorEnd:
			shift = pen.x - chunkX
		}
		if shift != 0 {
			for _, k := range chunk {
				k.m = translate(-shift, 0).mul(k.m)
			}
		}
		chunk = chunk[:0]
	}
	first := true
	for i := range items {
		it := &items[i]
		if !it.run {
			if it.hasX || it.hasY || first {
				endChunk()
			}
			if it.hasX {
				pen.x = it.x[0]
			}
			if it.hasY {
				pen.y = it.y[0]
			}
			if it.hasDX {
				pen.x += it.dx[0]
			}
			if it.hasDY {
				pen.y += it.dy[0]
			}
			if it.hasX || it.hasY || first {
				chunkX, anchor = pen.x, it.st.anchor
			}
			first = false
			continue
		}
		if it.text == "" || c.budget <= 0 {
			continue
		}
		c.budget--
		pa, adv := shapeRun(fm, it.text, it.st, pen)
		if len(pa.ops) > 0 && it.st.visible {
			rs := it.st
			kn := &node{m: identity, shape: &shape{
				path: pa, fill: c.paint(rs.fill, rs), stroke: c.paint(rs.stroke, rs),
				fillOpacity: rs.fillOpacity, strokeOpacity: rs.strokeOpacity,
				width: rs.strokeWidth, miter: rs.miterLimit, cap: rs.cap, join: rs.join,
				dashes: rs.dashes, dashOffset: rs.dashOffset, strokeFirst: rs.strokeFirst,
			}}
			plain := c.base
			c.finish(kn, &plain)
			n.kids = append(n.kids, kn)
			chunk = append(chunk, kn)
		}
		pen.x += adv
	}
	endChunk()
}

// textItems lists the items of e, a text element or one within it.
func (c *compiler) textItems(e *elem, st *style, items *[]textItem) {
	if !st.display {
		return
	}
	it := textItem{st: st}
	it.x, it.hasX = c.lengths(e, "x", c.vw)
	it.y, it.hasY = c.lengths(e, "y", c.vh)
	it.dx, it.hasDX = c.lengths(e, "dx", c.vw)
	it.dy, it.hasDY = c.lengths(e, "dy", c.vh)
	*items = append(*items, it)
	for _, k := range e.kids {
		switch k.name {
		case textRun:
			*items = append(*items, textItem{st: st, run: true, text: k.text})
		case "tspan", "a", "textPath":
			ks := c.style(k, st)
			c.textItems(k, &ks, items)
		}
	}
}

// lengths parses an attribute that is a list of lengths.
func (c *compiler) lengths(e *elem, name string, base float64) ([]float64, bool) {
	v, ok := e.attrs[name]
	if !ok {
		return nil, false
	}
	var out []float64
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		if l, ok := parseLength(f, base); ok {
			out = append(out, l)
		}
	}
	return out, len(out) > 0
}

// collapseSpaces collapses white space as browsers do for SVG text: runs
// of spaces, tabs and newlines are one space, and there is none at the
// start or end of the text.
func collapseSpaces(items []textItem) {
	space := true // the last character kept was a space, or there is none
	for i := range items {
		it := &items[i]
		if !it.run {
			continue
		}
		var b strings.Builder
		for _, r := range it.text {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
				if space {
					continue
				}
				space = true
				b.WriteByte(' ')
				continue
			}
			space = false
			b.WriteRune(r)
		}
		it.text = b.String()
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if !it.run {
			continue
		}
		it.text = strings.TrimRight(it.text, " ")
		if it.text != "" {
			break
		}
	}
}

// genericFamilies are what CSS names fonts by that fontscan knows under
// other names.
var genericFamilies = map[string]string{
	"system-ui": "sans-serif", "-apple-system": "sans-serif", "blinkmacsystemfont": "sans-serif",
	"ui-sans-serif": "sans-serif", "ui-serif": "serif", "ui-monospace": "monospace", "ui-rounded": "sans-serif",
}

// shapeRun lays out a run of text in the font its style asks for, from
// pen, returning the outlines of its glyphs and how far it advances. The
// caller holds fonts.mu.
func shapeRun(fm *fontscan.FontMap, text string, st *style, pen point) (path, float64) {
	var pa path
	size := st.fontSize
	if size <= 0 {
		return pa, 0
	}
	fams := make([]string, 0, len(st.fontFamily)+1)
	generic := false
	for _, f := range st.fontFamily {
		if g, ok := genericFamilies[strings.ToLower(f)]; ok {
			f = g
		}
		switch strings.ToLower(f) {
		case "sans-serif", "serif", "monospace", "cursive", "fantasy", "math", "emoji":
			generic = true
		}
		fams = append(fams, f)
	}
	if !generic {
		fams = append(fams, "sans-serif")
	}
	aspect := font.Aspect{Style: font.StyleNormal, Weight: font.Weight(st.fontWeight), Stretch: font.StretchNormal}
	if st.italic {
		aspect.Style = font.StyleItalic
	}
	fm.SetQuery(fontscan.Query{Families: fams, Aspect: aspect})
	runes := []rune(text)
	in := shaping.Input{Text: runes, RunEnd: len(runes), Direction: di.DirectionLTR, Size: fixed.Int26_6(size * 64)}
	runs := fonts.seg.Split(in, fm)
	if len(runs) == 0 || runs[0].Face == nil {
		return pa, 0
	}
	// The baseline, from the metrics of the first font.
	y := pen.y + baselineShift(runs[0].Face, st, size)
	x := pen.x
	for _, r := range runs {
		face := r.Face
		if face == nil {
			continue
		}
		out := fonts.shaper.Shape(r)
		scale := size / float64(face.Upem())
		for _, g := range out.Glyphs {
			gx := x + float64(g.XOffset)/64
			gy := y - float64(g.YOffset)/64
			if o, ok := face.GlyphData(g.GlyphID).(font.GlyphOutline); ok {
				appendOutline(&pa, o, gx, gy, scale)
			}
			x += float64(g.Advance)/64 + st.letterSpacing
		}
	}
	return pa, x - pen.x
}

// baselineShift returns how far below y the alphabetic baseline of text
// of style st is.
func baselineShift(face *font.Face, st *style, size float64) float64 {
	b := st.baseline
	if st.alignBaseline != baselineAuto {
		b = st.alignBaseline
	}
	if b == baselineAuto {
		return 0
	}
	scale := size / float64(face.Upem())
	asc, desc := 0.8*size, 0.2*size
	if ext, ok := face.FontHExtents(); ok {
		asc, desc = float64(ext.Ascender)*scale, -float64(ext.Descender)*scale
	}
	switch b {
	case baselineMiddle:
		xh := float64(face.LineMetric(font.XHeight)) * scale
		if xh <= 0 {
			xh = size / 2
		}
		return xh / 2
	case baselineCentral:
		return (asc - desc) / 2
	case baselineHanging:
		return 0.8 * asc
	case baselineTextTop:
		return asc
	case baselineTextBottom, baselineIdeographic:
		return -desc
	}
	return 0
}

// appendOutline adds the outline of a glyph, in font units with y up, at
// (x, y) scaled by scale.
func appendOutline(pa *path, o font.GlyphOutline, x, y, scale float64) {
	pt := func(p font.SegmentPoint) point {
		return point{x + float64(p.X)*scale, y - float64(p.Y)*scale}
	}
	for _, s := range o.Segments {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			pa.close()
			pa.moveTo(pt(s.Args[0]))
		case ot.SegmentOpLineTo:
			pa.lineTo(pt(s.Args[0]))
		case ot.SegmentOpQuadTo:
			pa.quadTo(pt(s.Args[0]), pt(s.Args[1]))
		case ot.SegmentOpCubeTo:
			pa.cubicTo(pt(s.Args[0]), pt(s.Args[1]), pt(s.Args[2]))
		}
	}
	pa.close()
}
