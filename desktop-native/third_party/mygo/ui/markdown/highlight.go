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
	// Current marks find's current match: a code block tells Highlighted
	// of the chunk of lines that holds it (alma patch).
	Current bool
}

// highlightSpans is spans, whose first rune is rune at of the text hs
// mark, with the highlights falling in them drawn (a code block's chunk
// of lines, alma patch); spans is left as it was.
func highlightSpans(spans []ui.Span, hs []Highlight, at, end int) (out []ui.Span, mine []Highlight) {
	for _, h := range hs {
		if h.End <= at || h.Start >= end {
			continue
		}
		h.Start, h.End = max(h.Start, at)-at, min(h.End, end)-at
		mine = append(mine, h)
	}
	if len(mine) == 0 {
		return spans, nil
	}
	return highlightPieces([]piece{{spans: spans}}, mine)[0].spans, mine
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

// isolateCurrent is ps with the run of the Current highlight among hs, when
// it lies in one piece of plain text, made a piece of its own (cur), which
// the paragraph builds as an inline element (Options.HighlightCurrent,
// alma patch). highlightPieces cut the spans at the highlight's ends, so
// it takes whole spans. ps is left as it was.
func isolateCurrent(ps []piece, hs []Highlight) []piece {
	k := -1
	for j := range hs {
		if hs[j].Current {
			k = j
			break
		}
	}
	if k < 0 {
		return ps
	}
	start, end := hs[k].Start, hs[k].End
	at := 0
	for i, pc := range ps {
		n := 0
		for _, sp := range pc.spans {
			n += utf8.RuneCountInString(sp.Text)
		}
		if start >= at+n {
			at += n
			continue
		}
		if pc.link != -1 || pc.repl != nil || pc.obj || end > at+n || start < at {
			return ps
		}
		var before, mid, after []ui.Span
		r := at
		for _, sp := range pc.spans {
			m := utf8.RuneCountInString(sp.Text)
			switch {
			case r+m <= start:
				before = append(before, sp)
			case r >= end:
				after = append(after, sp)
			case r >= start && r+m <= end:
				mid = append(mid, sp)
			default:
				return ps // a span across an end: not cut there
			}
			r += m
		}
		if len(mid) == 0 {
			return ps
		}
		out := make([]piece, 0, len(ps)+2)
		out = append(out, ps[:i]...)
		if len(before) > 0 {
			out = append(out, piece{link: -1, spans: before})
		}
		out = append(out, piece{link: -1, spans: mid, cur: true})
		if len(after) > 0 {
			out = append(out, piece{link: -1, spans: after})
		}
		return append(out, ps[i+1:]...)
	}
	return ps
}
