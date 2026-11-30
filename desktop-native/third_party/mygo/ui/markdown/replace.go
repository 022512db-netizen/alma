package markdown

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Replacement is what Options.Replace shows in place of runes [Start,
// End) of a paragraph's text.
type Replacement struct {
	Start, End int
	// Text is what shows instead.
	Text string
	// Build builds it, an inline element (ui.RichText, ui.Link) inside the
	// paragraph: s is Text in the style of the rune at Start.
	Build func(c *ui.Context, s ui.Span)
}

// original is the rune of the text before the replacement that rune at of
// the text after it shows, and false for one of the replacement's own.
func (r *Replacement) original(at int) (int, bool) {
	if at < r.Start {
		return at, true
	}
	n := utf8.RuneCountInString(r.Text)
	if at < r.Start+n {
		return 0, false
	}
	return at - n + (r.End - r.Start), true
}

// textOf is the paragraph's text, its spans' joined.
func (p *para) textOf() string {
	if !p.textOK {
		var b strings.Builder
		for _, pc := range p.pieces {
			for _, s := range pc.spans {
				b.WriteString(s.Text)
			}
		}
		p.text, p.textOK = b.String(), true
	}
	return p.text
}

// labelOf returns the paragraph's text with the source of its emoji
// objects, as 😀, in place of their U+FFFC (alma patch).
func (p *para) labelOf(src string) string {
	if !p.labelOK {
		var b strings.Builder
		r := 0
		for _, c := range p.textOf() {
			k, found := slices.BinarySearchFunc(p.objects, r, func(o mathObject, r int) int { return o.rune - r })
			if found && c == '\uFFFC' && p.objects[k].src <= p.objects[k].end && p.objects[k].end <= len(src) {
				b.WriteString(src[p.objects[k].src:p.objects[k].end])
			} else {
				b.WriteRune(c)
			}
			r++
		}
		p.label, p.labelOK = b.String(), true
	}
	return p.label
}

// replacePieces is ps with r in place: the runes [r.Start, r.End) cut out
// of the spans that hold them and r a piece of its own where they began.
// It reports false, leaving ps, when r doesn't fit the text.
func replacePieces(ps []piece, r *Replacement) ([]piece, bool) {
	if r.Build == nil || r.Start < 0 || r.End <= r.Start {
		return ps, false
	}
	out := make([]piece, 0, len(ps)+2)
	at := 0
	inserted := false
	var last ui.Span
	insert := func(style ui.Span) {
		s := ui.Span{Text: r.Text, Font: style.Font, Size: style.Size, Weight: style.Weight, Italic: style.Italic,
			Color: style.Color, Underline: style.Underline, Strikethrough: style.Strikethrough,
			DecorationColor: style.DecorationColor, Background: style.Background, Radius: style.Radius,
			LetterSpacing: style.LetterSpacing, Features: style.Features, Lang: style.Lang}
		out = append(out, piece{link: -1, repl: r, spans: []ui.Span{s}})
		inserted = true
	}
	for _, pc := range ps {
		cur := piece{link: pc.link, obj: pc.obj}
		flush := func() {
			if len(cur.spans) > 0 {
				out = append(out, cur)
				cur = piece{link: pc.link, obj: pc.obj}
			}
		}
		for _, sp := range pc.spans {
			n := utf8.RuneCountInString(sp.Text)
			a, b := at, at+n
			at = b
			if n > 0 {
				last = sp
			}
			if b <= r.Start || a >= r.End {
				cur.spans = append(cur.spans, sp)
				continue
			}
			rs := []rune(sp.Text)
			if a < r.Start {
				pre := sp
				pre.Text = string(rs[:r.Start-a])
				cur.spans = append(cur.spans, pre)
			}
			if !inserted {
				flush()
				insert(sp)
			}
			if b > r.End {
				post := sp
				post.Text = string(rs[r.End-a:])
				cur.spans = append(cur.spans, post)
			}
		}
		flush()
	}
	if !inserted {
		if r.Start > at {
			return ps, false
		}
		insert(last)
	}
	return out, true
}
