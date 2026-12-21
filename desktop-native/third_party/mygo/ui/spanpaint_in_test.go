package ui

import (
	"math/rand"
	"testing"

	"github.com/egoist/mygo/internal/text"
)

// TestSpanPaintInIsAt checks that in, which runs and textForeground read
// glyphs in order by, says what at's search does, empty spans included.
func TestSpanPaintInIsAt(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for range 2000 {
		sp := &spanPaint{}
		end := 0
		for n := r.Intn(8); n > 0; n-- {
			end += r.Intn(4) // empty spans too
			sp.styles = append(sp.styles, text.Span{End: end})
			sp.spans = append(sp.spans, Span{})
		}
		for c := -1; c <= end+2; c++ {
			at := sp.at(c)
			for k := -1; k < len(sp.styles); k++ {
				if got := sp.in(k, c); got != (at == k) {
					t.Fatalf("styles %v rune %d: in(%d) %v, at %d", sp.styles, c, k, got, at)
				}
			}
		}
	}
}
