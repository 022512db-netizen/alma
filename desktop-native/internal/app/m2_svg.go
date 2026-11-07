package app

// m2 SVG painter: draws the SVG beautiful-mermaid renders (m2_bm.go) with
// the Painter, as Chromium draws it in mermaid-block.tsx. It knows the
// vocabulary that renderer emits — g, rect, line, polyline, polygon,
// circle, ellipse, path (M L H V Q C Z), text with tspans, markers, group
// transforms — and the CSS of its style blocks: custom properties with
// var() and color-mix(), and rules of simple selectors (tag, classes,
// comma lists), which beat presentation attributes as in a browser.

import (
	"encoding/xml"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// m2SvgEl is an element of the SVG.
type m2SvgEl struct {
	tag   string
	attr  map[string]string
	kids  []*m2SvgEl
	text  string // character data, for a text's or tspan's run
	isTxt bool   // a character-data run among a text's children
}

// m2SvgRule is a CSS rule: its selectors and declarations.
type m2SvgRule struct {
	sels  []m2SvgSel
	decls map[string]string
	order int
}

type m2SvgSel struct {
	tag     string
	classes []string
}

func (s m2SvgSel) spec() int { return len(s.classes)*10 + map[bool]int{true: 1}[s.tag != ""] }

// m2SvgDoc is a parsed SVG.
type m2SvgDoc struct {
	w, h  float32
	root  *m2SvgEl
	rules []m2SvgRule
	ids   map[string]*m2SvgEl
}

// m2SvgParse parses the SVG beautiful-mermaid rendered.
func m2SvgParse(src string) (*m2SvgDoc, bool) {
	dec := xml.NewDecoder(strings.NewReader(src))
	dec.Strict = false
	var stack []*m2SvgEl
	doc := &m2SvgDoc{ids: map[string]*m2SvgEl{}}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			el := &m2SvgEl{tag: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				el.attr[a.Name.Local] = a.Value
			}
			if id := el.attr["id"]; id != "" {
				doc.ids[id] = el
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, el)
			} else if doc.root == nil {
				doc.root = el
			}
			stack = append(stack, el)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			p := stack[len(stack)-1]
			switch p.tag {
			case "style":
				doc.parseCSS(string(t))
			case "text", "tspan":
				p.kids = append(p.kids, &m2SvgEl{isTxt: true, text: string(t)})
			}
		}
	}
	if doc.root == nil || doc.root.tag != "svg" {
		return nil, false
	}
	w, _ := strconv.ParseFloat(doc.root.attr["width"], 32)
	h, _ := strconv.ParseFloat(doc.root.attr["height"], 32)
	if vb := strings.Fields(strings.ReplaceAll(doc.root.attr["viewBox"], ",", " ")); (w == 0 || h == 0) && len(vb) == 4 {
		w, _ = strconv.ParseFloat(vb[2], 32)
		h, _ = strconv.ParseFloat(vb[3], 32)
	}
	if w <= 0 || h <= 0 {
		return nil, false
	}
	doc.w, doc.h = float32(w), float32(h)
	return doc, true
}

// parseCSS adds the rules of a style block.
func (doc *m2SvgDoc) parseCSS(css string) {
	for {
		if i := strings.Index(css, "/*"); i >= 0 {
			if j := strings.Index(css[i+2:], "*/"); j >= 0 {
				css = css[:i] + css[i+2+j+2:]
				continue
			}
		}
		break
	}
	for {
		i := strings.IndexByte(css, '{')
		if i < 0 {
			return
		}
		j := strings.IndexByte(css[i:], '}')
		if j < 0 {
			return
		}
		sel, body := strings.TrimSpace(css[:i]), css[i+1:i+j]
		css = css[i+j+1:]
		if strings.HasPrefix(sel, "@") {
			continue
		}
		r := m2SvgRule{decls: map[string]string{}, order: len(doc.rules)}
		for _, s := range strings.Split(sel, ",") {
			s = strings.TrimSpace(s)
			if s == "" || strings.ContainsAny(s, " >+~[:") {
				continue
			}
			var ss m2SvgSel
			parts := strings.Split(s, ".")
			ss.tag = parts[0]
			ss.classes = parts[1:]
			r.sels = append(r.sels, ss)
		}
		for _, d := range m2SplitTop(body, ';') {
			k, v, ok := strings.Cut(d, ":")
			if !ok {
				continue
			}
			r.decls[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
		if len(r.sels) > 0 {
			doc.rules = append(doc.rules, r)
		}
	}
}

// m2SplitTop splits s on sep outside parentheses.
func m2SplitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// m2SvgInherited are the properties children take from their parents.
var m2SvgInherited = map[string]bool{
	"fill": true, "stroke": true, "stroke-width": true, "stroke-dasharray": true, "stroke-linecap": true,
	"stroke-linejoin": true, "font-size": true, "font-weight": true, "font-style": true, "font-family": true,
	"text-anchor": true, "fill-opacity": true, "stroke-opacity": true,
}

// m2SvgStyle is an element's computed style: its properties and the
// custom properties in scope.
type m2SvgStyle struct {
	props map[string]string
	vars  map[string]string
	alpha float32 // the opacity of the element and its ancestors
}

func (doc *m2SvgDoc) computed(el *m2SvgEl, parent *m2SvgStyle) *m2SvgStyle {
	st := &m2SvgStyle{props: map[string]string{}, vars: map[string]string{}, alpha: 1}
	if parent != nil {
		st.alpha = parent.alpha
		for k, v := range parent.vars {
			st.vars[k] = v
		}
		for k, v := range parent.props {
			if m2SvgInherited[k] {
				st.props[k] = v
			}
		}
	}
	// Presentation attributes, then rules by specificity and order, then
	// the style attribute.
	for k, v := range el.attr {
		switch k {
		case "id", "class", "style", "x", "y", "width", "height", "points", "d", "cx", "cy", "r", "rx", "ry",
			"x1", "y1", "x2", "y2", "dy", "dx", "transform", "viewBox", "xmlns":
			continue
		}
		st.props[k] = v
	}
	classes := strings.Fields(el.attr["class"])
	type hit struct {
		spec, order int
		decls       map[string]string
	}
	var hits []hit
	for _, r := range doc.rules {
		best := -1
		for _, s := range r.sels {
			if s.tag != "" && s.tag != el.tag {
				continue
			}
			ok := true
			for _, c := range s.classes {
				found := false
				for _, h := range classes {
					if h == c {
						found = true
						break
					}
				}
				if !found {
					ok = false
					break
				}
			}
			if ok && s.spec() > best {
				best = s.spec()
			}
		}
		if best >= 0 {
			hits = append(hits, hit{best, r.order, r.decls})
		}
	}
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && (hits[j].spec < hits[j-1].spec || hits[j].spec == hits[j-1].spec && hits[j].order < hits[j-1].order); j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	set := func(k, v string) {
		if strings.HasPrefix(k, "--") {
			// A property that refers to itself (the root's
			// --border:var(--border)) is a cycle: invalid, so that its
			// var()s take their fallbacks.
			if strings.Contains(v, "var("+k+")") || strings.Contains(v, "var("+k+",") {
				delete(st.vars, k)
				return
			}
			st.vars[k] = v
		} else {
			st.props[k] = v
		}
	}
	for _, h := range hits {
		for k, v := range h.decls {
			set(k, v)
		}
	}
	for _, d := range m2SplitTop(el.attr["style"], ';') {
		if k, v, ok := strings.Cut(d, ":"); ok {
			set(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	if o := st.props["opacity"]; o != "" {
		if a, err := strconv.ParseFloat(st.resolve(o, 0), 32); err == nil {
			st.alpha *= float32(max(0, min(1, a)))
		}
		delete(st.props, "opacity")
	}
	return st
}

// resolve substitutes the var()s of v.
func (st *m2SvgStyle) resolve(v string, depth int) string {
	for depth < 16 {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v
		}
		j, d := i+4, 1
		for ; j < len(v) && d > 0; j++ {
			switch v[j] {
			case '(':
				d++
			case ')':
				d--
			}
		}
		inner := v[i+4 : j-1]
		name, fb, hasFb := strings.Cut(inner, ",")
		val, ok := st.vars[strings.TrimSpace(name)]
		if !ok {
			if hasFb {
				val = strings.TrimSpace(fb)
			}
		}
		val = st.resolve(val, depth+1)
		v = v[:i] + val + v[j:]
		depth++
	}
	return v
}

// m2SvgColor parses a CSS color: hex, rgb()/rgba(), color-mix(in srgb),
// a few names. ok is false for none.
func m2SvgColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "none", "transparent":
		return ui.Color{}, false
	case "black":
		return ui.RGB(0, 0, 0), true
	case "white":
		return ui.RGB(255, 255, 255), true
	}
	if strings.HasPrefix(s, "#") {
		return ui.Hex(s), true
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "rgb") {
		i, j := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if i < 0 || j < i {
			return ui.Color{}, false
		}
		f := strings.FieldsFunc(s[i+1:j], func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(f) < 3 {
			return ui.Color{}, false
		}
		ch := func(t string) uint8 {
			if strings.HasSuffix(t, "%") {
				v, _ := strconv.ParseFloat(t[:len(t)-1], 64)
				return uint8(math.Round(max(0, min(255, v*2.55))))
			}
			v, _ := strconv.ParseFloat(t, 64)
			return uint8(math.Round(max(0, min(255, v))))
		}
		a := float32(1)
		if len(f) > 3 {
			t := f[3]
			if strings.HasSuffix(t, "%") {
				v, _ := strconv.ParseFloat(t[:len(t)-1], 32)
				a = float32(v / 100)
			} else {
				v, _ := strconv.ParseFloat(t, 32)
				a = float32(v)
			}
		}
		return ui.RGBA(ch(f[0]), ch(f[1]), ch(f[2]), a), true
	}
	if strings.HasPrefix(low, "color-mix(") && strings.HasSuffix(s, ")") {
		args := m2SplitTop(s[len("color-mix("):len(s)-1], ',')
		if len(args) != 3 {
			return ui.Color{}, false
		}
		part := func(t string) (ui.Color, float32, bool, bool) {
			t = strings.TrimSpace(t)
			pct := float32(-1)
			if k := strings.LastIndexByte(t, ' '); k >= 0 && strings.HasSuffix(t, "%") && !strings.HasSuffix(t[:k], ",") {
				if v, err := strconv.ParseFloat(t[k+1:len(t)-1], 32); err == nil {
					pct, t = float32(v)/100, strings.TrimSpace(t[:k])
				}
			}
			if strings.HasSuffix(t, "%") && !strings.HasSuffix(t, ")") {
				// "25% red": the percentage first.
				if k := strings.IndexByte(t, ' '); k > 0 {
					if v, err := strconv.ParseFloat(strings.TrimSuffix(t[:k], "%"), 32); err == nil {
						pct, t = float32(v)/100, strings.TrimSpace(t[k+1:])
					}
				}
			}
			c, ok := m2SvgColor(t)
			return c, pct, ok, pct >= 0
		}
		c1, p1, ok1, has1 := part(args[1])
		c2, p2, ok2, has2 := part(args[2])
		if !ok1 && !ok2 {
			return ui.Color{}, false
		}
		switch {
		case has1 && !has2:
			p2 = 1 - p1
		case !has1 && has2:
			p1 = 1 - p2
		case !has1 && !has2:
			p1, p2 = 0.5, 0.5
		}
		if p1+p2 > 0 {
			p2 /= p1 + p2
		}
		if !ok1 {
			c1 = c2.Alpha(0)
		}
		if !ok2 {
			c2 = c1.Alpha(0)
		}
		return c1.Mix(c2, p2), true
	}
	return ui.Color{}, false
}

// m2SvgNum parses a length in px, em taking size.
func m2SvgNum(s string, em float32) float32 {
	s = strings.TrimSpace(s)
	mul := float32(1)
	switch {
	case strings.HasSuffix(s, "em"):
		s, mul = s[:len(s)-2], em
	case strings.HasSuffix(s, "px"):
		s = s[:len(s)-2]
	}
	v, _ := strconv.ParseFloat(s, 32)
	return float32(v) * mul
}

func m2SvgNums(s string) []float32 {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
	out := make([]float32, 0, len(f))
	for _, t := range f {
		v, _ := strconv.ParseFloat(t, 32)
		out = append(out, float32(v))
	}
	return out
}

// m2SvgOp is one drawing step, in SVG units from the diagram's origin.
type m2SvgOp func(p *ui.Painter, x, y float32)

// m2SvgVars are the theme tokens the SVG's root style points at, from
// the reply's palette.
func m2SvgVars(col merColors) map[string]string {
	hex := func(c ui.Color) string {
		return "rgb(" + strconv.Itoa(int(c.R)) + " " + strconv.Itoa(int(c.G)) + " " + strconv.Itoa(int(c.B)) + " / " +
			strconv.FormatFloat(float64(c.A)/255, 'f', 4, 64) + ")"
	}
	return map[string]string{
		"--background": hex(col.bg), "--foreground": hex(col.fg), "--primary": hex(col.accent),
		"--border": hex(col.stroke), "--muted-foreground": hex(col.muted),
	}
}

// m2SvgDiagram compiles doc into a diagram drawn in col.
func m2SvgDiagram(doc *m2SvgDoc, col merColors) *merDiagram {
	base := &m2SvgStyle{props: map[string]string{"fill": "black"}, vars: m2SvgVars(col), alpha: 1}
	var ops []m2SvgOp
	cp := &m2SvgCompiler{doc: doc}
	cp.walk(doc.root, base, &ops)
	return &merDiagram{w: doc.w, h: doc.h, draw: func(p *ui.Painter, x, y float32) {
		for _, op := range ops {
			op(p, x, y)
		}
	}}
}

type m2SvgCompiler struct {
	doc *m2SvgDoc
}

func (cp *m2SvgCompiler) walk(el *m2SvgEl, parent *m2SvgStyle, ops *[]m2SvgOp) {
	switch el.tag {
	case "defs", "style", "marker", "title", "desc", "metadata":
		return
	}
	st := cp.doc.computed(el, parent)
	var mine []m2SvgOp
	switch el.tag {
	case "svg", "g":
		for _, k := range el.kids {
			if !k.isTxt {
				cp.walk(k, st, &mine)
			}
		}
	case "text":
		mine = cp.text(el, st)
	default:
		mine = cp.shape(el, st)
	}
	if len(mine) == 0 {
		return
	}
	op := func(p *ui.Painter, x, y float32) {
		for _, o := range mine {
			o(p, x, y)
		}
	}
	if t, ok := m2SvgTransform(el.attr["transform"]); ok {
		inner := op
		op = func(p *ui.Painter, x, y float32) {
			p.Transform(t, x, y, func() { inner(p, x, y) })
		}
	}
	*ops = append(*ops, op)
}

// m2SvgTransform parses translate / rotate / scale lists.
func m2SvgTransform(s string) (ui.Transform, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return ui.Transform{}, false
	}
	var t ui.Transform
	first := true
	add := func(n ui.Transform) {
		if first {
			t, first = n, false
		} else {
			// SVG applies the rightmost first.
			t = n.Then(t)
		}
	}
	for s != "" {
		i := strings.IndexByte(s, '(')
		j := strings.IndexByte(s, ')')
		if i < 0 || j < i {
			break
		}
		name, a := strings.TrimSpace(strings.Trim(s[:i], ", ")), m2SvgNums(s[i+1:j])
		s = strings.TrimSpace(s[j+1:])
		switch name {
		case "translate":
			if len(a) == 1 {
				a = append(a, 0)
			}
			if len(a) >= 2 {
				add(ui.Translation(a[0], a[1]))
			}
		case "scale":
			if len(a) == 1 {
				a = append(a, a[0])
			}
			if len(a) >= 2 {
				add(ui.Scaling(a[0], a[1]))
			}
		case "rotate":
			if len(a) == 1 {
				add(ui.Rotation(a[0]))
			} else if len(a) >= 3 {
				add(ui.Translation(-a[1], -a[2]).Then(ui.Rotation(a[0])).Then(ui.Translation(a[1], a[2])))
			}
		}
	}
	return t, !first
}

// paint is a resolved fill or stroke.
func (st *m2SvgStyle) paint(prop, opProp string) (ui.Color, bool) {
	v := st.resolve(st.props[prop], 0)
	c, ok := m2SvgColor(v)
	if !ok {
		return c, false
	}
	if o := st.props[opProp]; o != "" {
		if a, err := strconv.ParseFloat(st.resolve(o, 0), 32); err == nil {
			c = c.Alpha(float32(a))
		}
	}
	if st.alpha < 1 {
		c = c.Alpha(st.alpha)
	}
	return c, true
}

func (st *m2SvgStyle) num(prop string, def float32) float32 {
	v := strings.TrimSpace(st.resolve(st.props[prop], 0))
	if v == "" {
		return def
	}
	return m2SvgNum(v, 16)
}

func m2Attr(el *m2SvgEl, k string) float32 { return m2SvgNum(el.attr[k], 16) }

// m2SvgGeom is a shape's outline, in SVG units, and its vertices for
// markers.
type m2SvgGeom struct {
	build  func(pa *ui.Path, x, y float32)
	pts    [][2]float32
	closed bool
}

func m2SvgRoundRect(x, y, w, h, rx, ry float32) func(pa *ui.Path, ox, oy float32) {
	if rx == 0 && ry != 0 {
		rx = ry
	}
	if ry == 0 && rx != 0 {
		ry = rx
	}
	rx, ry = min(rx, w/2), min(ry, h/2)
	const k = 0.5522847
	return func(pa *ui.Path, ox, oy float32) {
		x, y := x+ox, y+oy
		if rx <= 0 || ry <= 0 {
			pa.MoveTo(x, y).LineTo(x+w, y).LineTo(x+w, y+h).LineTo(x, y+h).Close()
			return
		}
		pa.MoveTo(x+rx, y).LineTo(x+w-rx, y).
			CubeTo(x+w-rx+rx*k, y, x+w, y+ry-ry*k, x+w, y+ry).LineTo(x+w, y+h-ry).
			CubeTo(x+w, y+h-ry+ry*k, x+w-rx+rx*k, y+h, x+w-rx, y+h).LineTo(x+rx, y+h).
			CubeTo(x+rx-rx*k, y+h, x, y+h-ry+ry*k, x, y+h-ry).LineTo(x, y+ry).
			CubeTo(x, y+ry-ry*k, x+rx-rx*k, y, x+rx, y).Close()
	}
}

func m2SvgEllipse(cx, cy, rx, ry float32) func(pa *ui.Path, ox, oy float32) {
	const k = 0.5522847
	return func(pa *ui.Path, ox, oy float32) {
		cx, cy := cx+ox, cy+oy
		pa.MoveTo(cx+rx, cy).
			CubeTo(cx+rx, cy+ry*k, cx+rx*k, cy+ry, cx, cy+ry).
			CubeTo(cx-rx*k, cy+ry, cx-rx, cy+ry*k, cx-rx, cy).
			CubeTo(cx-rx, cy-ry*k, cx-rx*k, cy-ry, cx, cy-ry).
			CubeTo(cx+rx*k, cy-ry, cx+rx, cy-ry*k, cx+rx, cy).Close()
	}
}

// m2SvgPathD parses path data: M L H V Q C Z, absolute and relative.
func m2SvgPathD(d string) (func(pa *ui.Path, ox, oy float32), [][2]float32) {
	type cmd struct {
		op  byte
		pts []float32
	}
	var cmds []cmd
	var pts [][2]float32
	i := 0
	var cur, start [2]float32
	num := func() (float32, bool) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t') {
			i++
		}
		j := i
		if j < len(d) && (d[j] == '-' || d[j] == '+') {
			j++
		}
		dot := false
		for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' && !dot || d[j] == 'e') {
			if d[j] == '.' {
				dot = true
			}
			if d[j] == 'e' && j+1 < len(d) && d[j+1] == '-' {
				j++
			}
			j++
		}
		if j == i {
			return 0, false
		}
		v, err := strconv.ParseFloat(d[i:j], 32)
		i = j
		return float32(v), err == nil
	}
	var op byte
	for i < len(d) {
		c := d[i]
		if c == ' ' || c == ',' || c == '\n' || c == '\t' {
			i++
			continue
		}
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			op = c
			i++
			if op == 'Z' || op == 'z' {
				cmds = append(cmds, cmd{op: 'Z'})
				cur = start
				continue
			}
		}
		n := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'Q': 4, 'C': 6, 'T': 2, 'S': 4}[op&^0x20]
		if n == 0 {
			break
		}
		vals := make([]float32, n)
		ok := true
		for k := range n {
			if vals[k], ok = num(); !ok {
				break
			}
		}
		if !ok {
			break
		}
		rel := op >= 'a'
		abs := func(k int) [2]float32 {
			if rel {
				return [2]float32{cur[0] + vals[k], cur[1] + vals[k+1]}
			}
			return [2]float32{vals[k], vals[k+1]}
		}
		switch op &^ 0x20 {
		case 'M':
			cur = abs(0)
			start = cur
			cmds = append(cmds, cmd{'M', []float32{cur[0], cur[1]}})
			pts = append(pts, cur)
			if rel {
				op = 'l'
			} else {
				op = 'L'
			}
		case 'L', 'T':
			cur = abs(0)
			cmds = append(cmds, cmd{'L', []float32{cur[0], cur[1]}})
			pts = append(pts, cur)
		case 'H':
			if rel {
				cur[0] += vals[0]
			} else {
				cur[0] = vals[0]
			}
			cmds = append(cmds, cmd{'L', []float32{cur[0], cur[1]}})
			pts = append(pts, cur)
		case 'V':
			if rel {
				cur[1] += vals[0]
			} else {
				cur[1] = vals[0]
			}
			cmds = append(cmds, cmd{'L', []float32{cur[0], cur[1]}})
			pts = append(pts, cur)
		case 'Q', 'S':
			a, b := abs(0), abs(2)
			cmds = append(cmds, cmd{'Q', []float32{a[0], a[1], b[0], b[1]}})
			cur = b
			pts = append(pts, a, b)
		case 'C':
			a, b, e := abs(0), abs(2), abs(4)
			cmds = append(cmds, cmd{'C', []float32{a[0], a[1], b[0], b[1], e[0], e[1]}})
			cur = e
			pts = append(pts, a, b, e)
		}
	}
	return func(pa *ui.Path, ox, oy float32) {
		for _, c := range cmds {
			switch c.op {
			case 'M':
				pa.MoveTo(c.pts[0]+ox, c.pts[1]+oy)
			case 'L':
				pa.LineTo(c.pts[0]+ox, c.pts[1]+oy)
			case 'Q':
				pa.QuadTo(c.pts[0]+ox, c.pts[1]+oy, c.pts[2]+ox, c.pts[3]+oy)
			case 'C':
				pa.CubeTo(c.pts[0]+ox, c.pts[1]+oy, c.pts[2]+ox, c.pts[3]+oy, c.pts[4]+ox, c.pts[5]+oy)
			case 'Z':
				pa.Close()
			}
		}
	}, pts
}

func (cp *m2SvgCompiler) geom(el *m2SvgEl) (m2SvgGeom, bool) {
	switch el.tag {
	case "rect":
		x, y, w, h := m2Attr(el, "x"), m2Attr(el, "y"), m2Attr(el, "width"), m2Attr(el, "height")
		if w <= 0 || h <= 0 {
			return m2SvgGeom{}, false
		}
		return m2SvgGeom{build: m2SvgRoundRect(x, y, w, h, m2Attr(el, "rx"), m2Attr(el, "ry")), closed: true}, true
	case "circle":
		cx, cy, r := m2Attr(el, "cx"), m2Attr(el, "cy"), m2Attr(el, "r")
		if r <= 0 {
			return m2SvgGeom{}, false
		}
		return m2SvgGeom{build: func(pa *ui.Path, ox, oy float32) { pa.Circle(cx+ox, cy+oy, r) }, closed: true}, true
	case "ellipse":
		rx, ry := m2Attr(el, "rx"), m2Attr(el, "ry")
		if rx <= 0 || ry <= 0 {
			return m2SvgGeom{}, false
		}
		return m2SvgGeom{build: m2SvgEllipse(m2Attr(el, "cx"), m2Attr(el, "cy"), rx, ry), closed: true}, true
	case "line":
		pts := [][2]float32{{m2Attr(el, "x1"), m2Attr(el, "y1")}, {m2Attr(el, "x2"), m2Attr(el, "y2")}}
		return m2SvgGeom{build: m2SvgPoly(pts, false), pts: pts}, true
	case "polyline", "polygon":
		v := m2SvgNums(el.attr["points"])
		var pts [][2]float32
		for i := 0; i+1 < len(v); i += 2 {
			pts = append(pts, [2]float32{v[i], v[i+1]})
		}
		if len(pts) < 2 {
			return m2SvgGeom{}, false
		}
		closed := el.tag == "polygon"
		return m2SvgGeom{build: m2SvgPoly(pts, closed), pts: pts, closed: closed}, true
	case "path":
		b, pts := m2SvgPathD(el.attr["d"])
		if len(pts) == 0 {
			return m2SvgGeom{}, false
		}
		return m2SvgGeom{build: b, pts: pts}, true
	}
	return m2SvgGeom{}, false
}

func m2SvgPoly(pts [][2]float32, closed bool) func(pa *ui.Path, ox, oy float32) {
	return func(pa *ui.Path, ox, oy float32) {
		pa.MoveTo(pts[0][0]+ox, pts[0][1]+oy)
		for _, q := range pts[1:] {
			pa.LineTo(q[0]+ox, q[1]+oy)
		}
		if closed {
			pa.Close()
		}
	}
}

func (cp *m2SvgCompiler) shape(el *m2SvgEl, st *m2SvgStyle) []m2SvgOp {
	g, ok := cp.geom(el)
	if !ok {
		return nil
	}
	var ops []m2SvgOp
	fill, hasFill := st.paint("fill", "fill-opacity")
	if el.tag == "line" {
		hasFill = false
	}
	stroke, hasStroke := st.paint("stroke", "stroke-opacity")
	sw := st.num("stroke-width", 1)
	if sw <= 0 {
		hasStroke = false
	}
	join := ui.MiterJoin
	switch st.resolve(st.props["stroke-linejoin"], 0) {
	case "round":
		join = ui.RoundJoin
	case "bevel":
		join = ui.BevelJoin
	}
	capv := ui.ButtCap
	switch st.resolve(st.props["stroke-linecap"], 0) {
	case "round":
		capv = ui.RoundCap
	case "square":
		capv = ui.SquareCap
	}
	var dash []float32
	if d := st.resolve(st.props["stroke-dasharray"], 0); d != "" && d != "none" {
		dash = m2SvgNums(d)
	}
	if hasFill {
		ops = append(ops, func(p *ui.Painter, x, y float32) {
			var pa ui.Path
			g.build(&pa, x, y)
			p.FillPath(&pa, fill)
		})
	}
	if hasStroke {
		ops = append(ops, func(p *ui.Painter, x, y float32) {
			var pa ui.Path
			g.build(&pa, x, y)
			pa.Join(join).Cap(capv)
			if len(dash) > 0 {
				pa.Dash(0, dash...)
			}
			p.StrokePath(&pa, sw, stroke)
		})
	}
	// Markers, at the ends of open shapes.
	if len(g.pts) >= 2 {
		n := len(g.pts)
		if m := cp.marker(st, "marker-end"); m != nil {
			a, b := g.pts[n-2], g.pts[n-1]
			ops = append(ops, cp.markerOp(m, st, b, a, b, sw))
		}
		if m := cp.marker(st, "marker-start"); m != nil {
			a, b := g.pts[0], g.pts[1]
			ops = append(ops, cp.markerOp(m, st, a, a, b, sw))
		}
	}
	return ops
}

func (cp *m2SvgCompiler) marker(st *m2SvgStyle, prop string) *m2SvgEl {
	v := strings.TrimSpace(st.props[prop])
	if !strings.HasPrefix(v, "url(#") || !strings.HasSuffix(v, ")") {
		return nil
	}
	m := cp.doc.ids[v[5:len(v)-1]]
	if m == nil || m.tag != "marker" {
		return nil
	}
	return m
}

// markerOp draws marker m at vertex at, its direction that of a→b, scaled
// by the stroke's width (markerUnits strokeWidth).
func (cp *m2SvgCompiler) markerOp(m *m2SvgEl, st *m2SvgStyle, at, a, b [2]float32, sw float32) m2SvgOp {
	ang := float32(0)
	orient := m.attr["orient"]
	if orient == "auto" || orient == "auto-start-reverse" {
		ang = float32(math.Atan2(float64(b[1]-a[1]), float64(b[0]-a[0])) * 180 / math.Pi)
		if orient == "auto-start-reverse" && at == a && at != b {
			ang += 180
		}
	} else if v, err := strconv.ParseFloat(orient, 32); err == nil {
		ang = float32(v)
	}
	refX, refY := m2Attr(m, "refX"), m2Attr(m, "refY")
	// The marker's content is styled from the marker, not the shape.
	ms := cp.doc.computed(m, &m2SvgStyle{props: map[string]string{"fill": "black"}, vars: st.vars, alpha: st.alpha})
	var inner []m2SvgOp
	for _, k := range m.kids {
		if !k.isTxt {
			ks := cp.doc.computed(k, ms)
			inner = append(inner, cp.shape(k, ks)...)
		}
	}
	t := ui.Translation(-refX, -refY).Then(ui.Scaling(sw, sw)).Then(ui.Rotation(ang)).Then(ui.Translation(at[0], at[1]))
	return func(p *ui.Painter, x, y float32) {
		p.Transform(t.Then(ui.Translation(x, y)), 0, 0, func() {
			for _, o := range inner {
				o(p, 0, 0)
			}
		})
	}
}

// m2SvgRun is a shaped run of a text.
type m2SvgRun struct {
	g []ui.Glyph
	w float32
	c ui.Color
}

type m2SvgChunk struct {
	x, y   float32
	anchor string
	runs   []m2SvgRun
}

func (cp *m2SvgCompiler) text(el *m2SvgEl, st *m2SvgStyle) []m2SvgOp {
	var chunks []*m2SvgChunk
	size := st.num("font-size", 16)
	x := m2Attr(el, "x")
	y := m2Attr(el, "y") + m2SvgNum(el.attr["dy"], size)
	x += m2SvgNum(el.attr["dx"], size)
	cur := &m2SvgChunk{x: x, y: y, anchor: st.resolve(st.props["text-anchor"], 0)}
	chunks = append(chunks, cur)
	pen := [2]float32{x, y}
	var walk func(e *m2SvgEl, s *m2SvgStyle)
	walk = func(e *m2SvgEl, s *m2SvgStyle) {
		for _, k := range e.kids {
			if k.isTxt {
				t := strings.Join(strings.Fields(k.text), " ")
				if strings.HasPrefix(k.text, " ") && t != "" {
					t = " " + t
				}
				if strings.HasSuffix(k.text, " ") && t != "" && !strings.HasSuffix(t, " ") {
					t += " "
				}
				if t == "" {
					continue
				}
				fsz := s.num("font-size", 16)
				w := 400
				switch fw := strings.TrimSpace(s.resolve(s.props["font-weight"], 0)); fw {
				case "bold":
					w = 700
				case "normal", "":
				default:
					if v, err := strconv.Atoi(fw); err == nil {
						w = v
					}
				}
				f := ui.Font{Size: fsz, Weight: w, Italic: strings.Contains(s.props["font-style"], "italic")}
				if fam := s.resolve(s.props["font-family"], 0); strings.Contains(fam, "mono") || strings.Contains(fam, "Mono") {
					f.Family = m2SvgMonoFamily
				}
				g := ui.Shape(t, f)
				gw := float32(0)
				if n := len(g); n > 0 {
					gw = g[n-1].X + g[n-1].Advance
				}
				c, ok := s.paint("fill", "fill-opacity")
				if !ok {
					c = ui.Color{}
				}
				cur.runs = append(cur.runs, m2SvgRun{g: g, w: gw, c: c})
				pen[0] += gw
				continue
			}
			if k.tag != "tspan" {
				continue
			}
			ks := cp.doc.computed(k, s)
			ksz := ks.num("font-size", 16)
			nx, ny := pen[0], pen[1]
			_, hasX := k.attr["x"]
			_, hasY := k.attr["y"]
			if hasX {
				nx = m2Attr(k, "x")
			}
			if hasY {
				ny = m2Attr(k, "y")
			}
			nx += m2SvgNum(k.attr["dx"], ksz)
			ny += m2SvgNum(k.attr["dy"], ksz)
			if hasX || hasY {
				cur = &m2SvgChunk{x: nx, y: ny, anchor: st.resolve(st.props["text-anchor"], 0)}
				chunks = append(chunks, cur)
			} else if ny != pen[1] || nx != pen[0] {
				cur = &m2SvgChunk{x: nx, y: ny, anchor: "start"}
				chunks = append(chunks, cur)
			}
			pen = [2]float32{nx, ny}
			walk(k, ks)
		}
	}
	walk(el, st)
	var ops []m2SvgOp
	for _, ch := range chunks {
		if len(ch.runs) == 0 {
			continue
		}
		total := float32(0)
		for _, r := range ch.runs {
			total += r.w
		}
		x0 := ch.x
		switch ch.anchor {
		case "middle":
			x0 -= total / 2
		case "end":
			x0 -= total
		}
		ch := ch
		ops = append(ops, func(p *ui.Painter, ox, oy float32) {
			px := x0
			for _, r := range ch.runs {
				if r.c.A > 0 {
					p.Glyphs(r.g, ox+px, oy+ch.y, r.c)
				}
				px += r.w
			}
		})
	}
	return ops
}

// m2SvgMonoFamily is the font of the diagrams' .mono text, the SVG's own
// list ('JetBrains Mono', 'SF Mono', … ui-monospace), not Alma's code font.
const m2SvgMonoFamily = "JetBrains Mono, SF Mono, monospace"
