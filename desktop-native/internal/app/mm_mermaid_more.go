package app

// mm_mermaid_more.go: native layouts for the mermaid diagram types neither
// beautiful-mermaid nor merParse drew — timeline, pie and mindmap — so a
// reply's (or a markdown artifact's) block is a diagram, not its source.

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// mmHue is the i-th of a set of distinct colors around the accent's hue.
func mmHue(i int, col merColors) ui.Color {
	h, s, _ := polRGBToHSL(col.accent)
	_, _, bl := polRGBToHSL(col.bg)
	l := 52.0
	if bl < 50 {
		l = 60
	}
	s = math.Max(50, math.Min(72, s))
	h = math.Mod(h+float64(i)*137.508, 360)
	return polHSLToRGB(h, s, l)
}

// mmWrap breaks s into lines no wider than maxW, at spaces where it can.
func mmWrap(s string, size float32, weight int, maxW float32) merText {
	f := ui.Font{Size: size, Weight: weight}
	width := func(t string) float32 {
		g := ui.Shape(t, f)
		if n := len(g); n > 0 {
			return g[n-1].X + g[n-1].Advance
		}
		return 0
	}
	var out []string
	for _, para := range strings.Split(strings.NewReplacer("<br/>", "\n", "<br />", "\n", "<br>", "\n", "\\n", "\n").Replace(s), "\n") {
		para = strings.TrimSpace(para)
		for para != "" {
			if width(para) <= maxW {
				out = append(out, para)
				break
			}
			// The longest prefix that fits, backed off to its last space.
			cut, sp := 0, -1
			for i, r := range para {
				end := i + utf8.RuneLen(r)
				if width(para[:end]) > maxW {
					break
				}
				cut = end
				if r == ' ' {
					sp = i
				}
			}
			if cut == 0 {
				_, n := utf8.DecodeRuneInString(para)
				cut = n
			} else if sp > 0 && cut < len(para) && para[cut] != ' ' {
				cut = sp
			}
			out = append(out, strings.TrimSpace(para[:cut]))
			para = strings.TrimSpace(para[cut:])
		}
	}
	return merShape(strings.Join(out, "\n"), size, weight)
}

// ---- timeline ----

type mmPeriod struct {
	text    merText
	events  []merText
	section int // -1: none
}

func mmTimeline(lines []string, col merColors) (*merDiagram, bool) {
	const pad, gap, colMax = 16, 14, 180
	var (
		title    merText
		hasTitle bool
		sections []merText
		periods  []*mmPeriod
	)
	cur := -1
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "title ") || l == "title":
			title, hasTitle = mmWrap(strings.TrimSpace(strings.TrimPrefix(l, "title")), 16, 600, 600), true
		case strings.HasPrefix(l, "section ") || l == "section":
			sections = append(sections, mmWrap(strings.TrimSpace(strings.TrimPrefix(l, "section")), 13, 600, colMax))
			cur = len(sections) - 1
		case strings.HasPrefix(l, "accTitle") || strings.HasPrefix(l, "accDescr"):
		default:
			parts := strings.Split(l, ":")
			var p *mmPeriod
			if strings.HasPrefix(l, ":") && len(periods) > 0 {
				p = periods[len(periods)-1]
			} else {
				p = &mmPeriod{text: mmWrap(strings.TrimSpace(parts[0]), 13, 600, colMax), section: cur}
				periods = append(periods, p)
			}
			for _, e := range parts[1:] {
				if e = strings.TrimSpace(e); e != "" {
					p.events = append(p.events, mmWrap(e, 12, 400, colMax))
				}
			}
		}
	}
	if len(periods) == 0 {
		return nil, false
	}
	// Column widths, and the rows' heights.
	ws := make([]float32, len(periods))
	ph := float32(0)
	for i, p := range periods {
		w := p.text.w
		for _, e := range p.events {
			w = max(w, e.w)
		}
		ws[i] = max(96, w+24)
		ph = max(ph, p.text.h+18)
	}
	// A section's header spans its periods; widen them when its title
	// does not fit.
	for si, s := range sections {
		span, n, first := float32(0), 0, -1
		for i, p := range periods {
			if p.section == si {
				if first < 0 {
					first = i
				}
				span += ws[i]
				n++
			}
		}
		if n == 0 {
			continue
		}
		span += float32(n-1) * gap
		if need := s.w + 24; need > span {
			extra := (need - span) / float32(n)
			for i, p := range periods {
				if p.section == si {
					ws[i] += extra
				}
			}
		}
	}
	sh := float32(0)
	for _, s := range sections {
		sh = max(sh, s.h+16)
	}
	evH := float32(0)
	for _, p := range periods {
		h := float32(0)
		for _, e := range p.events {
			h += e.h + 14 + 10
		}
		evH = max(evH, h)
	}
	total := float32(0)
	for _, w := range ws {
		total += w
	}
	total += float32(len(periods)-1) * gap
	w := pad*2 + total
	top := float32(pad)
	if hasTitle {
		w = max(w, title.w+pad*2)
		top += title.h + 14
	}
	secY := top
	if sh > 0 {
		top += sh + 10
	}
	perY := top
	axisY := perY + ph + 18
	evY := axisY + 18
	h := evY + evH + pad
	colorOf := func(i int) ui.Color {
		if periods[i].section >= 0 {
			return mmHue(periods[i].section, col)
		}
		return mmHue(i, col)
	}
	d := &merDiagram{w: w, h: h}
	d.draw = func(pt *ui.Painter, x0, y0 float32) {
		if hasTitle {
			title.draw(pt, x0+w/2, y0+pad+title.h/2, col.fg)
		}
		left := x0 + (w-total)/2
		xs := make([]float32, len(periods))
		x := left
		for i := range periods {
			xs[i] = x
			x += ws[i] + gap
		}
		// Sections.
		for si, s := range sections {
			lo, hi := float32(-1), float32(0)
			for i, p := range periods {
				if p.section == si {
					if lo < 0 {
						lo = xs[i]
					}
					hi = xs[i] + ws[i]
				}
			}
			if lo < 0 {
				continue
			}
			c := mmHue(si, col)
			r := ui.Rect{X: lo, Y: y0 + secY, W: hi - lo, H: sh}
			pt.Fill(r, col.bg.Mix(c, 0.28), 6)
			pt.Stroke(r, c.Mix(col.bg, 0.2), 6, 1)
			s.draw(pt, r.X+r.W/2, r.Y+r.H/2, col.fg)
		}
		// The axis, an arrow to the right.
		ay := y0 + axisY
		pt.Line(left-6, ay, left+total+6, ay, 2, col.line)
		merArrowHead(pt, left+total+12, ay, 1, 0, col.line)
		for i, p := range periods {
			c := colorOf(i)
			cx := xs[i] + ws[i]/2
			r := ui.Rect{X: xs[i], Y: y0 + perY, W: ws[i], H: ph}
			pt.Fill(r, col.bg.Mix(c, 0.22), 6)
			pt.Stroke(r, c.Mix(col.bg, 0.15), 6, 1.5)
			p.text.draw(pt, cx, r.Y+r.H/2, col.fg)
			pt.Fill(ui.Rect{X: cx - 5, Y: ay - 5, W: 10, H: 10}, col.bg, 5)
			pt.Fill(ui.Rect{X: cx - 4, Y: ay - 4, W: 8, H: 8}, c, 4)
			if len(p.events) == 0 {
				continue
			}
			ey := y0 + evY
			last := ey
			for _, e := range p.events {
				last = ey + (e.h+14)/2
				ey += e.h + 14 + 10
			}
			var line ui.Path
			line.MoveTo(cx, ay+5).LineTo(cx, last).Dash(0, 3, 3)
			pt.StrokePath(&line, 1, c.Mix(col.bg, 0.2))
			ey = y0 + evY
			for _, e := range p.events {
				er := ui.Rect{X: xs[i] + 4, Y: ey, W: ws[i] - 8, H: e.h + 14}
				pt.Fill(er, col.bg.Mix(c, 0.1), 5)
				pt.Stroke(er, c.Mix(col.bg, 0.45), 5, 1)
				e.draw(pt, er.X+er.W/2, er.Y+er.H/2, col.fg)
				ey += er.H + 10
			}
		}
	}
	return d, true
}

// ---- pie ----

func mmPie(head []string, lines []string, col merColors) (*merDiagram, bool) {
	const pad, R = 16, 110
	showData := false
	for _, f := range head[1:] {
		if f == "showData" {
			showData = true
		}
	}
	var (
		title    merText
		hasTitle bool
		labels   []merText
		values   []float64
		sum      float64
	)
	for _, l := range lines {
		switch {
		case l == "showData":
			showData = true
		case strings.HasPrefix(l, "title ") || l == "title":
			title, hasTitle = mmWrap(strings.TrimSpace(strings.TrimPrefix(l, "title")), 16, 600, 520), true
		case strings.HasPrefix(l, "pie"):
			// "pie title X" on the head line is handled below.
		default:
			k := strings.LastIndex(l, ":")
			if k < 0 {
				continue
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(l[k+1:]), 64)
			if err != nil || v < 0 {
				continue
			}
			label := merUnquote(l[:k])
			values = append(values, v)
			sum += v
			labels = append(labels, mmWrap(label, 12, 400, 220))
		}
	}
	if len(head) > 2 && head[1] == "title" {
		title, hasTitle = mmWrap(strings.Join(head[2:], " "), 16, 600, 520), true
	} else if len(head) > 3 && head[1] == "showData" && head[2] == "title" {
		title, hasTitle = mmWrap(strings.Join(head[3:], " "), 16, 600, 520), true
	}
	if len(values) == 0 || sum <= 0 {
		return nil, false
	}
	legend := make([]merText, len(labels))
	legW, legH := float32(0), float32(0)
	for i := range labels {
		s := strconv.FormatFloat(values[i]/sum*100, 'f', 1, 64) + "%"
		if showData {
			s = strconv.FormatFloat(values[i], 'f', -1, 64) + " · " + s
		}
		legend[i] = merShape(s, 11, 400)
		legW = max(legW, 18+labels[i].w+8+legend[i].w)
		legH += max(labels[i].h, 14) + 8
	}
	w := pad + 2*R + 32 + legW + pad
	top := float32(pad)
	if hasTitle {
		w = max(w, title.w+2*pad)
		top += title.h + 14
	}
	h := top + max(2*R, legH) + pad
	pct := make([]merText, len(values))
	for i, v := range values {
		pct[i] = merShape(strconv.FormatFloat(v/sum*100, 'f', 0, 64)+"%", 11, 600)
	}
	d := &merDiagram{w: w, h: h}
	d.draw = func(pt *ui.Painter, x0, y0 float32) {
		if hasTitle {
			title.draw(pt, x0+w/2, y0+pad+title.h/2, col.fg)
		}
		body := max(2*R, legH)
		cx, cy := x0+pad+R, y0+top+body/2
		a := -math.Pi / 2
		for i, v := range values {
			sweep := v / sum * 2 * math.Pi
			c := mmHue(i, col)
			var pa ui.Path
			pa.MoveTo(cx, cy)
			steps := max(2, int(sweep/(math.Pi/90)))
			for k := 0; k <= steps; k++ {
				t := a + sweep*float64(k)/float64(steps)
				pa.LineTo(cx+R*float32(math.Cos(t)), cy+R*float32(math.Sin(t)))
			}
			pa.Close()
			pt.FillPath(&pa, c)
			if len(values) > 1 {
				pt.StrokePath(&pa, 1.5, col.bg)
			}
			if v/sum >= 0.04 {
				m := a + sweep/2
				pct[i].draw(pt, cx+0.64*R*float32(math.Cos(m)), cy+0.64*R*float32(math.Sin(m)), ui.Color{R: 255, G: 255, B: 255, A: 255})
			}
			a += sweep
		}
		lx := x0 + pad + 2*R + 32
		ly := cy - legH/2
		for i := range labels {
			rh := max(labels[i].h, 14)
			pt.Fill(ui.Rect{X: lx, Y: ly + rh/2 - 5, W: 10, H: 10}, mmHue(i, col), 2)
			labels[i].drawLeft(pt, lx+18, ly+rh/2, col.fg)
			legend[i].drawLeft(pt, lx+18+labels[i].w+8, ly+rh/2, col.muted)
			ly += rh + 8
		}
	}
	return d, true
}

// drawLeft draws t left-aligned at x, centered on cy.
func (t merText) drawLeft(p *ui.Painter, x, cy float32, c ui.Color) {
	y := cy - t.h/2
	lh := t.size * 1.25
	for _, g := range t.lines {
		p.Glyphs(g, x, y+lh*0.5+t.size*0.36, c)
		y += lh
	}
}

// ---- mindmap ----

type mmNode struct {
	text   merText
	shape  string // circle, round, square, plain
	indent int
	kids   []*mmNode
	parent *mmNode
	color  ui.Color
	depth  int
	w, h   float32
	sub    float32 // the subtree's height
	x, y   float32 // center
	side   float32 // +1 right, -1 left
}

// mmMindNode reads a mindmap line's text and shape: `id((text))`,
// `id[text]`, `id(text)`, `))text((`, `)text(`, `{{text}}` or bare text.
func mmMindNode(s string) (string, string) {
	if k := strings.Index(s, ":::"); k >= 0 {
		s = strings.TrimSpace(s[:k])
	}
	shapes := []struct{ open, close, shape string }{
		{"((", "))", "circle"}, {"))", "((", "round"}, {"{{", "}}", "round"}, {"[", "]", "square"}, {"(", ")", "round"}, {")", "(", "round"},
	}
	for _, sh := range shapes {
		if i := strings.Index(s, sh.open); i >= 0 && strings.HasSuffix(s, sh.close) && i+len(sh.open) <= len(s)-len(sh.close) {
			return merUnquote(s[i+len(sh.open) : len(s)-len(sh.close)]), sh.shape
		}
	}
	return merUnquote(s), "plain"
}

func mmMindmap(src string, col merColors) (*merDiagram, bool) {
	const pad, xgap, ygap = 16, 44, 10
	var root *mmNode
	var stack []*mmNode
	started := false
	for _, raw := range strings.Split(src, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(t, "mindmap") {
				started = true
			}
			continue
		}
		if strings.HasPrefix(t, "::icon(") {
			continue
		}
		indent := 0
		for _, r := range raw {
			if r == ' ' {
				indent++
			} else if r == '\t' {
				indent += 4
			} else {
				break
			}
		}
		text, shape := mmMindNode(t)
		n := &mmNode{indent: indent, shape: shape}
		if root == nil {
			n.text = mmWrap(text, 15, 600, 200)
			root = n
			stack = []*mmNode{n}
			continue
		}
		for len(stack) > 1 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		par := stack[len(stack)-1]
		if indent <= root.indent {
			par = root
		}
		n.parent = par
		n.depth = par.depth + 1
		size := float32(13)
		if n.depth > 1 {
			size = 12
		}
		n.text = mmWrap(text, size, map[bool]int{true: 600, false: 400}[n.depth == 1], 200)
		par.kids = append(par.kids, n)
		stack = append(stack, n)
	}
	if root == nil {
		return nil, false
	}
	var size func(n *mmNode)
	size = func(n *mmNode) {
		n.w, n.h = n.text.w+24, n.text.h+14
		if n.shape == "circle" {
			r := max(n.w, n.h)
			n.w, n.h = r, r
		}
		kh := float32(0)
		for i, k := range n.kids {
			size(k)
			if i > 0 {
				kh += ygap
			}
			kh += k.sub
		}
		n.sub = max(n.h, kh)
	}
	size(root)
	root.color = col.accent
	for i, k := range root.kids {
		var paint func(n *mmNode, c ui.Color)
		paint = func(n *mmNode, c ui.Color) {
			n.color = c
			for _, kk := range n.kids {
				paint(kk, c)
			}
		}
		paint(k, mmHue(i+1, col))
	}
	// Root's children split between the right and the left.
	var right, left []*mmNode
	rh, lh := float32(0), float32(0)
	for _, k := range root.kids {
		if rh <= lh {
			right = append(right, k)
			rh += k.sub + ygap
		} else {
			left = append(left, k)
			lh += k.sub + ygap
		}
	}
	var place func(n *mmNode, side, top float32)
	place = func(n *mmNode, side, top float32) {
		n.side = side
		n.y = top + n.sub/2
		kh := float32(0)
		for i, k := range n.kids {
			if i > 0 {
				kh += ygap
			}
			kh += k.sub
		}
		y := n.y - kh/2
		for _, k := range n.kids {
			k.x = n.x + side*(n.w/2+xgap+k.w/2)
			place(k, side, y)
			y += k.sub + ygap
		}
	}
	placeSide := func(kids []*mmNode, side float32) {
		total := float32(0)
		for i, k := range kids {
			if i > 0 {
				total += ygap
			}
			total += k.sub
		}
		y := -total / 2
		for _, k := range kids {
			k.x = side * (root.w/2 + xgap + k.w/2)
			place(k, side, y)
			y += k.sub + ygap
		}
	}
	root.x, root.y = 0, 0
	placeSide(right, 1)
	placeSide(left, -1)
	var all []*mmNode
	var walk func(n *mmNode)
	walk = func(n *mmNode) {
		all = append(all, n)
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(root)
	minX, minY, maxX, maxY := float32(math.MaxFloat32), float32(math.MaxFloat32), float32(-math.MaxFloat32), float32(-math.MaxFloat32)
	for _, n := range all {
		minX, maxX = min(minX, n.x-n.w/2), max(maxX, n.x+n.w/2)
		minY, maxY = min(minY, n.y-n.h/2), max(maxY, n.y+n.h/2)
	}
	d := &merDiagram{w: maxX - minX + 2*pad, h: maxY - minY + 2*pad}
	d.draw = func(pt *ui.Painter, x0, y0 float32) {
		ox, oy := x0+pad-minX, y0+pad-minY
		for _, n := range all {
			if n.parent == nil {
				continue
			}
			p := n.parent
			sx, sy := ox+p.x+n.side*p.w/2, oy+p.y
			if p.shape == "circle" || p == root {
				sx = ox + p.x + n.side*p.w/2*0.9
			}
			ex, ey := ox+n.x-n.side*n.w/2, oy+n.y
			if n.shape == "plain" && n.depth > 1 {
				ey = oy + n.y + n.h/2 - 2 // its underline
			}
			if p.shape == "plain" && p.depth > 1 {
				sy = oy + p.y + p.h/2 - 2
			}
			mx := (sx + ex) / 2
			var pa ui.Path
			pa.MoveTo(sx, sy).CubeTo(mx, sy, mx, ey, ex, ey)
			wd := float32(2.5)
			if n.depth > 1 {
				wd = 1.5
			}
			pt.StrokePath(&pa, wd, n.color.Mix(col.bg, 0.15))
		}
		for _, n := range all {
			r := ui.Rect{X: ox + n.x - n.w/2, Y: oy + n.y - n.h/2, W: n.w, H: n.h}
			txt := col.fg
			switch {
			case n == root:
				rad := float32(10)
				if n.shape == "circle" {
					rad = n.w / 2
				}
				pt.Fill(r, n.color, rad)
				txt = ui.Color{R: 255, G: 255, B: 255, A: 255}
			case n.shape == "circle":
				pt.Fill(r, col.bg.Mix(n.color, 0.25), n.w/2)
				pt.Stroke(r, n.color, n.w/2, 1.5)
			case n.depth == 1:
				rad := float32(8)
				if n.shape == "square" {
					rad = 3
				}
				pt.Fill(r, col.bg.Mix(n.color, 0.25), rad)
				pt.Stroke(r, n.color, rad, 1.5)
			default:
				rad := float32(6)
				if n.shape == "square" {
					rad = 3
				}
				if n.shape != "plain" {
					pt.Fill(r, col.bg.Mix(n.color, 0.12), rad)
					pt.Stroke(r, n.color.Mix(col.bg, 0.3), rad, 1)
				} else {
					pt.Line(r.X+4, r.Y+r.H-2, r.X+r.W-4, r.Y+r.H-2, 1.5, n.color.Mix(col.bg, 0.2))
				}
			}
			n.text.draw(pt, r.X+r.W/2, r.Y+r.H/2, txt)
		}
	}
	return d, true
}
