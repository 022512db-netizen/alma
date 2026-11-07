package app

// Composite states for stateDiagram (pol_mermaid.go): beautiful-mermaid
// draws `state X { … }` as a group box (renderGroup: a 28px header in
// --_group-hdr with the name at 12px 600 in --_text-sec, x+12) around its
// children. Natively the children are laid out as their own diagram and
// the composite is one node of the outer one that draws it inside, so
// transitions to and from X meet the group's border as they do there.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// mzStateComp is a composite state lifted out of its diagram.
type mzStateComp struct {
	label string
	lines []string
}

// mzStateComposites splits the top-level `state X {…}` blocks out of
// lines: what is left (with a reference to a child state outside its
// block pointed at the composite) and the blocks by id.
func mzStateComposites(lines []string) ([]string, map[string]*mzStateComp, []string) {
	var out []string
	var order []string
	comps := map[string]*mzStateComp{}
	var cur *mzStateComp
	depth := 0
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if cur != nil {
			if polStComp.MatchString(l) {
				depth++
			} else if l == "}" {
				depth--
				if depth == 0 {
					cur = nil
					continue
				}
			}
			cur.lines = append(cur.lines, l)
			continue
		}
		if m := polStComp.FindStringSubmatch(l); m != nil {
			cur = &mzStateComp{label: m[2], lines: []string{}}
			if m[1] != "" {
				cur.label = m[1]
			}
			if prev := comps[m[2]]; prev != nil {
				cur = prev
			} else {
				comps[m[2]] = cur
				order = append(order, m[2])
			}
			depth = 1
			continue
		}
		out = append(out, l)
	}
	if len(comps) == 0 {
		return lines, nil, nil
	}
	// Children referenced from outside their composite: the composite.
	owner := map[string]string{}
	for id, c := range comps {
		for _, l := range c.lines {
			if m := polStTrans.FindStringSubmatch(l); m != nil {
				for _, s := range []string{m[1], m[2]} {
					if s != "[*]" {
						owner[s] = id
					}
				}
			}
		}
	}
	for i, l := range out {
		if m := polStTrans.FindStringSubmatch(l); m != nil {
			from, to := m[1], m[2]
			if o, ok := owner[from]; ok && comps[from] == nil {
				from = o
			}
			if o, ok := owner[to]; ok && comps[to] == nil {
				to = o
			}
			if from != m[1] || to != m[2] {
				out[i] = from + " --> " + to
				if m[3] != "" {
					out[i] += ": " + m[3]
				}
			}
		}
	}
	return out, comps, order
}

// mzStateGroups gives each composite its node: a group around its
// children's own diagram.
func mzStateGroups(b *polMerBuilder, comps map[string]*mzStateComp, order []string, col merColors) {
	for _, id := range order {
		c := comps[id]
		inner, ok := polMerState(c.lines, col)
		if !ok {
			inner = nil
		}
		ns := b.node(id)
		ns.label, ns.shape = c.label, "rect"
		ns.box = &polMerBox{kind: "group", name: polShape(c.label, 12, 600, "", false), inner: inner}
	}
}

// mzGroupHdr is renderGroup's header: FONT_SIZES.groupHeader + 16.
const mzGroupHdr = 28

// mzGroupPad is the room around the children: the inner diagram's own
// 24px padding, kept whole (a back edge's detour lane and label run in it).
const mzGroupPad = 24

func mzGroupSize(n *merNode) {
	bx := n.pol
	w, h := bx.name.w+24, float32(mzGroupHdr+2*mzGroupPad)
	if bx.inner != nil {
		w = max(w, bx.inner.w-2*(24-mzGroupPad))
		h = mzGroupHdr + bx.inner.h - 2*(24-mzGroupPad)
	}
	n.w, n.h = w, h
}

func mzGroupDraw(p *ui.Painter, r ui.Rect, n *merNode, col merColors) {
	bx := n.pol
	p.Fill(r, col.bg, 0)
	if bx.inner != nil {
		off := float32(24 - mzGroupPad)
		bx.inner.draw(p, r.X+(r.W-bx.inner.w)/2, r.Y+mzGroupHdr-off)
	}
	hdr := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: mzGroupHdr}
	p.Fill(hdr, col.bg.Mix(col.fg, 0.05), 0)
	p.Stroke(hdr, col.stroke, 0, 1)
	polTextAt(p, bx.name, r.X+12, r.Y+mzGroupHdr/2, col.fg.Mix(col.bg, 0.4))
	p.Stroke(r, col.stroke, 0, 1)
}
