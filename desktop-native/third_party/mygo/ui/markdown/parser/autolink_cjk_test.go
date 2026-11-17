package parser

import "testing"

// A bare link written straight before full-width or Arabic punctuation
// stops at it (after T3Code #36779).
func TestBareLinkStopsAtSentencePunct(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"见 https://alma.now，然后", "https://alma.now"},
		{"打开 https://alma.now/docs。", "https://alma.now/docs"},
		{"زر https://alma.now، ثم", "https://alma.now"},
		{"هل https://alma.now/a؟", "https://alma.now/a"},
		{"看 www.alma.now）好", "http://www.alma.now"},
		{"https://zh.wikipedia.org/wiki/中文", "https://zh.wikipedia.org/wiki/中文"},
		{"https://example.com/a.", "https://example.com/a"},
	} {
		d := Parse(c.src)
		got := ""
		for j := 1; j < d.Len(); j++ {
			for _, in := range d.Inlines(j) {
				if in.Kind == Link {
					got = in.Dest
				}
			}
		}
		if got != c.want {
			t.Errorf("%q links %q, want %q", c.src, got, c.want)
		}
	}
}
