package app

// ExcelPreview's table is an auto-layout <table className="w-full">:
// columns take their max-content width when the panel has room (sharing
// the rest), shrink toward their widest word when it does not, and a
// cell's text wraps at its column (td: white-space normal, collapsed
// whitespace, vertical-align middle). azXlGeom is that layout for the
// native grid: column edges plus variable row heights, still virtualized.
// The first azXlMeasureRows rows are measured up front and set the column
// widths; rows past them are measured, and wrap, as the view reaches them
// (fa3_xlsx.go).

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

const azXlMeasureRows = 2000

type azXlGeom struct {
	cols  int
	mrows int
	numW  float32
	maxW  []float32 // per column, max-content + padding + border
	minW  []float32 // per column, widest word + padding + border
	cw    []float32 // mrows×cols max-content text widths
	avail float32
	xs    []float32 // column left edges; xs[cols] is the table's right edge
	tops  []float32 // tops[r]: row r's top, r ≤ mrows
	textH map[int]float32
	ugen  int // the colW generation laid out (ux24_xlcols.go)
}

// azXlFont is a row's font: the header row is font-medium.
func azXlFont(r int) ui.Font {
	if r == 0 {
		return ui.Font{Size: textSm, LineHeight: lhSm, Weight: 500}
	}
	return ui.Font{Size: textSm, LineHeight: lhSm}
}

// azXlCollapse is HTML's white-space: normal for a cell's text.
func azXlCollapse(v string) string {
	if !strings.ContainsAny(v, "\n\r\t") && !strings.Contains(v, "  ") && strings.TrimSpace(v) == v {
		return v
	}
	return strings.Join(strings.Fields(v), " ")
}

// azXlSheetGeom measures s once: collapses whitespace in every cell and
// takes the max- and min-content widths of the measured rows.
func azXlSheetGeom(s *apSheet) *azXlGeom {
	if s.az != nil {
		return s.az
	}
	for _, row := range s.rows {
		for k, v := range row {
			if v != "" {
				row[k] = azXlCollapse(v)
			}
		}
	}
	g := &azXlGeom{cols: s.cols, mrows: min(len(s.rows), azXlMeasureRows), textH: map[int]float32{}}
	g.maxW = make([]float32, g.cols)
	g.minW = make([]float32, g.cols)
	g.cw = make([]float32, g.mrows*g.cols)
	edge := float32(2*apXlCellPadX + 1)
	words := map[string]float32{}
	for k := range g.maxW {
		g.maxW[k], g.minW[k] = edge, edge
	}
	for r := 0; r < g.mrows; r++ {
		f := azXlFont(r)
		for k, v := range s.rows[r] {
			if v == "" {
				continue
			}
			tw, _ := ui.ShapeText(v, f, 0).Size()
			g.cw[r*g.cols+k] = tw
			g.maxW[k] = max(g.maxW[k], tw+edge)
			mw := tw
			if strings.IndexByte(v, ' ') >= 0 {
				mw = fa3XlWordW(v, f, words) // fa3_xlsx.go: the widest word is min-content
			}
			g.minW[k] = max(g.minW[k], mw+edge)
		}
	}
	// fa3_xlsx.go: the rows past them widen the columns too.
	g.fa3XlWidths(s, words, edge)
	nw := fa3XlNumW(len(s.rows), azXlFont(1)) // fa3_xlsx.go: the widest row number
	g.numW = max(40, nw+edge)
	g.avail = -1
	s.az = g
	return g
}

// layout fits the columns to avail (the panel less p-4) and sizes the
// measured rows' heights at those widths.
func (g *azXlGeom) layout(s *apSheet, avail float32) {
	if g.avail >= 0 && azAbs32(g.avail-avail) < 0.5 && g.ugen == s.colW.gen {
		return
	}
	g.avail, g.ugen = avail, s.colW.gen
	sumMax, sumMin := g.numW, g.numW
	for k := range g.maxW {
		sumMax += g.maxW[k]
		sumMin += g.minW[k]
	}
	w := make([]float32, g.cols)
	numW := g.numW
	switch {
	case sumMax <= avail && sumMax > 0:
		grow := avail / sumMax
		numW *= grow
		for k := range w {
			w[k] = g.maxW[k] * grow
		}
	case sumMin < avail:
		t := (avail - sumMin) / (sumMax - sumMin)
		for k := range w {
			w[k] = g.minW[k] + (g.maxW[k]-g.minW[k])*t
		}
	default:
		copy(w, g.minW)
	}
	s.colW.apply(w) // ux24_xlcols.go
	g.xs = make([]float32, g.cols+1)
	x := numW
	for k := range w {
		g.xs[k] = x
		x += w[k]
	}
	g.xs[g.cols] = x
	clear(g.textH)
	g.tops = make([]float32, g.mrows+1)
	y := float32(0)
	for r := 0; r < g.mrows; r++ {
		g.tops[r] = y
		th := float32(16.25)
		f := azXlFont(r)
		for k := 0; k < g.cols; k++ {
			tw := w[k] - 2*apXlCellPadX - 1
			if g.cw[r*g.cols+k] <= tw+0.5 {
				continue
			}
			_, h := ui.ShapeText(s.rows[r][k], f, tw).Size()
			g.textH[r*g.cols+k] = h
			th = max(th, h)
		}
		y += 3.25*2 + th + 2 - 1
	}
	g.tops[g.mrows] = y
}

// numW is the row-number column's width after layout.
func (g *azXlGeom) numColW() float32 {
	if len(g.xs) == 0 {
		return g.numW
	}
	return g.xs[0]
}

// top is row r's top edge.
func (g *azXlGeom) top(r int) float32 {
	if r <= g.mrows {
		return g.tops[r]
	}
	return g.tops[g.mrows] + float32(r-g.mrows)*(apXlRowH-1)
}

// height is row r's height, both borders included.
func (g *azXlGeom) height(r int) float32 {
	return g.top(r+1) - g.top(r) + 1
}

// tableH is the height of n rows.
func (g *azXlGeom) tableH(n int) float32 {
	return g.top(n) + 1
}

// rowAt is the row under y.
func (g *azXlGeom) rowAt(y float32) int {
	if y >= g.tops[g.mrows] {
		return g.mrows + int((y-g.tops[g.mrows])/(apXlRowH-1))
	}
	return max(0, sort.Search(g.mrows+1, func(i int) bool { return g.tops[i] > y })-1)
}

// cellTextH is cell (r, k)'s text height: wrapped, or one line.
func (g *azXlGeom) cellTextH(r, k int) float32 {
	if h, ok := g.textH[r*g.cols+k]; ok {
		return h
	}
	return 16.25
}

func azAbs32(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
