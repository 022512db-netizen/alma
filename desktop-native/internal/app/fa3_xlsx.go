package app

// fa3_xlsx.go: every row of ExcelPreview's table wraps at its column, as
// the <table> does, not only the first azXlMeasureRows. Rows past them are
// measured as the view reaches them, a bounded batch per frame (another
// frame follows while rows in view are unmeasured); the column widths stay
// those the first fa3XlWidthRows rows give.

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// fa3XlFrameRows is how many rows a frame measures at most.
const fa3XlFrameRows = 4000

// fa3XlReach measures the rows down to the end of the view at scroll y,
// viewH tall, and reports whether rows in view are still unmeasured.
func (g *azXlGeom) fa3XlReach(s *apSheet, y, viewH float32) bool {
	n := len(s.rows)
	budget := fa3XlFrameRows
	for g.mrows < n && len(g.xs) == g.cols+1 {
		want := g.rowAt(y+viewH) + 5
		if want < g.mrows {
			return false
		}
		if budget <= 0 {
			return true
		}
		to := min(n, want+1, g.mrows+budget)
		to = min(n, max(to, g.mrows+64))
		budget -= to - g.mrows
		g.fa3XlMeasure(s, to)
	}
	return false
}

// fa3XlMeasure measures rows g.mrows..to at the laid-out column widths.
func (g *azXlGeom) fa3XlMeasure(s *apSheet, to int) {
	y := g.tops[g.mrows]
	g.tops = g.tops[:g.mrows]
	for r := g.mrows; r < to; r++ {
		g.tops = append(g.tops, y)
		th := float32(16.25)
		f := azXlFont(r)
		row := s.rows[r]
		for k := 0; k < g.cols; k++ {
			v := ""
			if k < len(row) {
				v = row[k]
			}
			tw := float32(0)
			if v != "" {
				tw, _ = ui.ShapeText(v, f, 0).Size()
			}
			g.cw = append(g.cw, tw)
			avail := g.xs[k+1] - g.xs[k] - 2*apXlCellPadX - 1
			if tw <= avail+0.5 {
				continue
			}
			_, h := ui.ShapeText(v, f, avail).Size()
			g.textH[r*g.cols+k] = h
			th = max(th, h)
		}
		y += 3.25*2 + th + 2 - 1
	}
	g.tops = append(g.tops, y)
	g.mrows = to
}

// fa3XlWordW is the min-content width of v: its widest word, as a table
// cell's min-content is (the most runes is not the widest: "2028" is
// wider than "Item"). words caches the widths a sheet's cells share.
func fa3XlWordW(v string, f ui.Font, words map[string]float32) float32 {
	mw := float32(0)
	for _, w := range strings.Fields(v) {
		ww, ok := words[w]
		if !ok {
			ww, _ = ui.ShapeText(w, f, 0).Size()
			words[w] = ww
		}
		mw = max(mw, ww)
	}
	return mw
}

// fa3XlNumW is the widest of the row numbers 1..n: as many of the widest
// digit as n has digits ("2048" is wider than "2101").
func fa3XlNumW(n int, f ui.Font) float32 {
	dw := float32(0)
	for d := '0'; d <= '9'; d++ {
		w, _ := ui.ShapeText(string(d), f, 0).Size()
		dw = max(dw, w)
	}
	return dw * float32(len(strconv.Itoa(max(n, 1))))
}

// fa3XlWidthRows is how many rows the column widths take: the <table>
// takes every row; this bounds a huge sheet's first layout.
const fa3XlWidthRows = 20000

// fa3XlWidths widens the columns' max- and min-content widths by the rows
// past the measured ones, up to fa3XlWidthRows.
func (g *azXlGeom) fa3XlWidths(s *apSheet, words map[string]float32, edge float32) {
	for r := g.mrows; r < min(len(s.rows), fa3XlWidthRows); r++ {
		f := azXlFont(r)
		for k, v := range s.rows[r] {
			if v == "" || k >= g.cols {
				continue
			}
			tw, _ := ui.ShapeText(v, f, 0).Size()
			g.maxW[k] = max(g.maxW[k], tw+edge)
			mw := tw
			if strings.IndexByte(v, ' ') >= 0 {
				mw = fa3XlWordW(v, f, words)
			}
			g.minW[k] = max(g.minW[k], mw+edge)
		}
	}
}
