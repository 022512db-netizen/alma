package app

import (
	"fmt"
	"math"
	"sort"

	"github.com/egoist/mygo/ui"
)

// sgBox is one probed element of a settings page, in window DIPs.
type sgBox struct {
	Kind       string
	X, Y, W, H float32
	// Nested: inside a card or a page-level block (the grid's rules are
	// for what sits on the page column itself).
	Nested bool
	// Top: not inside any other probed element but the page column; the
	// page's own children, sgCardGap apart.
	Top bool
}

func (b sgBox) right() float32  { return b.X + b.W }
func (b sgBox) bottom() float32 { return b.Y + b.H }

// sgLayout is what one frame of a settings page measured.
type sgLayout struct {
	Page  sgBox
	Boxes []sgBox
	// Left and Right are the page column's edges: every card's.
	Left, Right float32
	// Gaps are the vertical gaps between the page's own children, top to
	// bottom.
	Gaps []float32
	// Bad lists every way the frame breaks the grid.
	Bad []string
}

var sgKindName = map[int]string{
	sgProbeCard: "card", sgProbeBlock: "block", sgProbePage: "page", sgProbeSection: "section",
	sgProbeRowText: "rowText", sgProbeRowCtl: "rowCtl",
}

func sgContains(o, i sgBox) bool {
	const e = 0.5
	return i.X >= o.X-e && i.right() <= o.right()+e && i.Y >= o.Y-e && i.bottom() <= o.bottom()+e
}

// sgMeasure draws one frame of tt with the probe on and checks it
// against the grid: every card, section and block on the page column
// spans it, the page's children are sgCardGap apart, and every row's
// title and controls sit sgCardPadX inside its card.
func sgMeasure(tt *ui.Tester) sgLayout {
	var got []sgProbed
	sgProbe = &got
	tt.Frame()
	sgProbe = nil
	var l sgLayout
	var boxes []sgBox
	for _, g := range got {
		r := g.r
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		b := sgBox{Kind: sgKindName[g.kind], X: r.X, Y: r.Y, W: r.W, H: r.H}
		if g.kind == sgProbePage {
			l.Page = b
			continue
		}
		boxes = append(boxes, b)
	}
	l.Left, l.Right = l.Page.X, l.Page.right()
	near := func(a, b float32) bool { return float32(math.Abs(float64(a-b))) <= 0.5 }
	for i := range boxes {
		b := &boxes[i]
		b.Top = true
		for j, o := range boxes {
			if i == j || !sgContains(o, *b) || (sgContains(*b, o) && j > i) {
				continue // identical boxes: the first drawn is the outer
			}
			b.Top = false
			if o.Kind == "card" || o.Kind == "block" {
				b.Nested = true
			}
		}
	}
	var tops []sgBox
	for _, b := range boxes {
		switch {
		case b.Kind == "rowText" || b.Kind == "rowCtl":
			// A row of a card: its text starts, and its controls end,
			// sgCardPadX inside the card's border.
			var card *sgBox
			for j := range boxes {
				o := boxes[j]
				if o.Kind == "card" && sgContains(o, b) && (card == nil || sgContains(*card, o)) {
					card = &boxes[j]
				}
			}
			if card == nil {
				continue
			}
			if b.Kind == "rowText" && !near(b.X, card.X+sgRule+sgCardPadX) {
				l.Bad = append(l.Bad, fmt.Sprintf("row text at x=%.1f, not %.1f (card x=%.1f)", b.X, card.X+sgRule+sgCardPadX, card.X))
			}
			if b.Kind == "rowCtl" && !near(b.right(), card.right()-sgRule-sgCardPadX) {
				l.Bad = append(l.Bad, fmt.Sprintf("row control ends at x=%.1f, not %.1f (card right=%.1f)", b.right(), card.right()-sgRule-sgCardPadX, card.right()))
			}
		case !b.Nested:
			if !near(b.X, l.Left) || !near(b.right(), l.Right) {
				l.Bad = append(l.Bad, fmt.Sprintf("%s at y=%.1f spans %.1f–%.1f, not the page's %.1f–%.1f", b.Kind, b.Y, b.X, b.right(), l.Left, l.Right))
			}
			if b.Top {
				tops = append(tops, b)
			}
		}
	}
	sort.SliceStable(tops, func(i, j int) bool { return tops[i].Y < tops[j].Y })
	for i := 1; i < len(tops); i++ {
		g := tops[i].Y - tops[i-1].bottom()
		l.Gaps = append(l.Gaps, g)
		if !near(g, sgCardGap) {
			l.Bad = append(l.Bad, fmt.Sprintf("gap %.1f (not %d) between the %s at y=%.1f and the %s at y=%.1f", g, sgCardGap, tops[i-1].Kind, tops[i-1].Y, tops[i].Kind, tops[i].Y))
		}
	}
	if len(tops) > 0 && !near(tops[0].Y, l.Page.Y) {
		l.Bad = append(l.Bad, fmt.Sprintf("first %s at y=%.1f, not the page's top %.1f", tops[0].Kind, tops[0].Y, l.Page.Y))
	}
	l.Boxes = boxes
	return l
}
