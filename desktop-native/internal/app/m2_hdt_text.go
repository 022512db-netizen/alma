package app

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// m2HdtNaturalSpan places a shaped span from x0 at the font's own advances,
// as Electron's TerminalText does (white-space: pre spans, no cell grid: a
// fallback glyph such as ➜ or a CJK character takes its own width). It
// returns where each rune starts and the span's width; g's X becomes the
// row's. It stands in for hdtGridSpan.
func m2HdtNaturalSpan(text string, g []ui.Glyph, x0 float32) (xs []float32, w float32) {
	nr := utf8.RuneCountInString(text)
	start := make([]float32, nr+1)
	for i := range start {
		start[i] = -1
	}
	end := float32(0)
	for i := range g {
		if c := g[i].Cluster; c >= 0 && c < nr && (start[c] < 0 || g[i].X < start[c]) {
			start[c] = g[i].X
		}
		end = max(end, g[i].X+g[i].Advance)
	}
	start[nr] = end
	for i := nr - 1; i >= 0; i-- {
		if start[i] < 0 {
			start[i] = start[i+1]
		}
	}
	xs = make([]float32, nr)
	for i := range xs {
		xs[i] = x0 + start[i]
	}
	for i := range g {
		g[i].X += x0
	}
	return xs, end
}

// m2If is c ? a : b.
func m2If[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}
