package markdown

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Highlight is a run of a paragraph's text that Options.Highlight marks,
// as find in page does: runes [Start, End) of the text drawn on
// Background, in Color when it is set (text of any color stays legible
// on the mark).
type Highlight struct {
	Start, End int
	Background ui.Color
	Color      ui.Color
}

// highlightPieces is ps with each of hs drawn on its background: the
// spans that hold a highlight's ends are cut there. ps is left as it was
// (its spans are the view's cache); hs is in order and doesn't overlap.
func highlightPieces(ps []piece, hs []Highlight) []piece {
	if len(hs) == 0 {
		return ps
	}
	out := make([]piece, len(ps))
	at, h := 0, 0
	for k, pc := range ps {
		np := pc
		np.spans = nil
		for _, sp := range pc.spans {
			n := utf8.RuneCountInString(sp.Text)
			a, b := at, at+n
			at = b
			for h < len(hs) && hs[h].End <= a {
				h++
			}
			if n == 0 || h >= len(hs) || hs[h].Start >= b {
				np.spans = append(np.spans, sp)
				continue
			}
			rs := []rune(sp.Text)
			cur := a
			for j := h; j < len(hs) && hs[j].Start < b && cur < b; j++ {
				s, e := max(hs[j].Start, cur), min(hs[j].End, b)
				if e <= s {
					continue
				}
				if s > cur {
					pre := sp
					pre.Text = string(rs[cur-a : s-a])
					np.spans = append(np.spans, pre)
				}
				mid := sp
				mid.Text = string(rs[s-a : e-a])
				mid.Background = hs[j].Background
				if hs[j].Color != (ui.Color{}) {
					mid.Color = hs[j].Color
				}
				mid.Radius = max(mid.Radius, 2)
				np.spans = append(np.spans, mid)
				cur = e
			}
			if cur < b {
				post := sp
				post.Text = string(rs[cur-a:])
				np.spans = append(np.spans, post)
			}
		}
		out[k] = np
	}
	return out
}
