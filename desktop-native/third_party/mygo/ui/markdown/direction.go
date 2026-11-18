package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// A list, quote or <details> fold reads in the direction of its text, as
// T3Code's markdownTextDirection gives such blocks a dir: Arabic or Hebrew
// ones in a left-to-right window put their bullets, numbers, quote bar and
// disclosure on the right, and English ones in a right-to-left window on
// the left. Paragraphs need none of this: a line already aligns by its
// first strong character.

// dirScan caps how much of a block blockDir reads: enough to tell its
// language, while a long list streams in.
const dirScan = 4096

// isRTLLetter reports whether r is a letter of a right-to-left script:
// Hebrew through Arabic Extended-A, their presentation forms, and the
// supplementary right-to-left blocks.
func isRTLLetter(r rune) bool {
	return r >= 0x0590 && r <= 0x08FF ||
		r >= 0xFB1D && r <= 0xFDFF ||
		r >= 0xFE70 && r <= 0xFEFF ||
		r >= 0x10800 && r <= 0x10FFF ||
		r >= 0x1E800 && r <= 0x1EFFF
}

// textDir is the direction most of s's words read in, by the first letter
// of each, so Arabic prose that opens with an English term (where CSS's
// dir="auto" goes wrong) still reads right to left; a tie goes to the
// first word. Code between backticks and HTML tags don't count. ok is
// false when s has no letters.
func textDir(s string) (d ui.Direction, ok bool) {
	if len(s) > dirScan {
		s = s[:dirScan]
	}
	rtl, ltr := 0, 0
	first := -1
	inWord, code, tag := false, false, false
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == '`':
			code = !code
			inWord = false
			continue
		case code:
			continue
		case r == '<' && !tag:
			tag = true
			continue
		case tag:
			if r == '>' {
				tag = false
			}
			continue
		}
		if unicode.IsSpace(r) {
			inWord = false
			continue
		}
		if inWord || !unicode.IsLetter(r) {
			continue
		}
		inWord = true
		if isRTLLetter(r) {
			rtl++
			if first < 0 {
				first = 1
			}
		} else {
			ltr++
			if first < 0 {
				first = 0
			}
		}
	}
	switch {
	case first < 0:
		return ui.LeftToRight, false
	case rtl > ltr || rtl == ltr && first == 1:
		return ui.RightToLeft, true
	}
	return ui.LeftToRight, true
}

// detailsDir is a <details> tag's own dir="rtl" or dir="ltr".
func detailsDir(head string) (ui.Direction, bool) {
	end := strings.IndexByte(head, '>')
	if end < 0 {
		return ui.LeftToRight, false
	}
	tag := strings.ToLower(head[:end])
	for _, q := range []string{`"`, `'`, ``} {
		if strings.Contains(tag, "dir="+q+"rtl") {
			return ui.RightToLeft, true
		}
		if strings.Contains(tag, "dir="+q+"ltr") {
			return ui.LeftToRight, true
		}
	}
	return ui.LeftToRight, false
}

// blockDir is the direction blocks first through last's Next-1 read in,
// when it isn't the one they are built in: their own, for a fold, or
// their text's.
func (st *viewState) blockDir(c *ui.Context, first, last int, details bool) (ui.Direction, bool) {
	d := st.doc
	b := d.Block(first)
	if !details && b.Kind != parser.List && b.Kind != parser.Quote {
		return ui.LeftToRight, false
	}
	dir, ok := ui.LeftToRight, false
	if details {
		dir, ok = detailsDir(d.Lines(first))
	}
	if !ok {
		src := d.Source()
		end := d.Block(last).End
		if b.Start < 0 || end > len(src) || b.Start >= end {
			return ui.LeftToRight, false
		}
		dir, ok = textDir(src[b.Start:end])
	}
	if !ok || dir == c.Direction() {
		return ui.LeftToRight, false
	}
	return dir, true
}
