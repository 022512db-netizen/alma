package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// artGHL caches a chunk's highlighted lines. The diff text is re-parsed
// every frame, so the key is the content itself, not a pointer.
var artGHL = map[string][][]ui.Span{}

// artGHighlight tokenizes a chunk's lines (joined, so multi-line strings
// and comments carry state) with the Files tab's tokenizer and palette,
// which already carry shiki's one-light / one-dark-pro colours.
func artGHighlight(path string, dark bool, lines []artGLine) [][]ui.Span {
	var b strings.Builder
	b.WriteString(strconv.Itoa(x2CodeGen(dark))) // x2_codetheme.go: a new scheme re-colours
	if dark {
		b.WriteString("d")
	} else {
		b.WriteString("l")
	}
	// The count keeps a chunk of no lines apart from one of an empty
	// line: their texts join the same, and the second indexes line 0.
	b.WriteString(strconv.Itoa(len(lines)))
	b.WriteByte('|')
	b.WriteString(path)
	b.WriteByte(0)
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(artGClipLine(l.text))
	}
	key := b.String()
	if sp, ok := artGHL[key]; ok {
		return sp
	}
	pal := x2CodePal(dark) // x2_codetheme.go: the base46 scheme's colours
	text := key[strings.IndexByte(key, 0)+1:]
	toks := artTokenize(editor.LanguageFor(path), text)
	out := make([][]ui.Span, len(lines))
	for i := range out {
		if i >= len(toks) {
			out[i] = []ui.Span{{Text: artDiffTabs(artGClipLine(lines[i].text)), Color: pal[artRText]}}
			continue
		}
		sp := make([]ui.Span, 0, len(toks[i]))
		for _, r := range toks[i] {
			sp = append(sp, ui.Span{Text: r.text, Color: pal[r.role], Italic: r.role == artRComment})
		}
		out[i] = sp
	}
	// A commit of a few hundred files shows that many chunks a frame: a
	// smaller cap emptied the cache every frame and re-tokenized it all.
	if len(artGHL) > 4096 {
		clear(artGHL)
	}
	artGHL[key] = out
	return out
}

// artGLineMax is how much of a diff line is shown: a minified bundle's
// one line runs to megabytes, and laying it out stalls every frame.
const artGLineMax = 1000

// artGClipLine is s made safe to lay out on one line (artGSafeLine), cut
// to artGLineMax bytes on a rune boundary, with an ellipsis when cut.
func artGClipLine(s string) string {
	s = artGSafeLine(s)
	if len(s) <= artGLineMax {
		return s
	}
	i := artGLineMax
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + "…"
}

// artGSafeLine is a diff line as one line of text: a CRLF file's
// trailing \r goes, and what a text layout takes as a line break or a
// direction change (control characters, \r, form feed, NEL, U+2028/9,
// bidi embeddings and overrides) or cannot draw (invalid UTF-8) shows as
// a visible stand-in, as Control Pictures, instead.
func artGSafeLine(s string) string {
	s = strings.TrimSuffix(s, "\r")
	clean := true
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n <= 1 || artGUnsafeRune(r) {
			clean = false
			break
		}
		i += n
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == utf8.RuneError && n <= 1:
			b.WriteRune(utf8.RuneError)
		case r < 0x20:
			b.WriteRune(0x2400 + r) // ␀..␟
		case r == 0x7f:
			b.WriteRune('␡')
		case artGUnsafeRune(r):
			b.WriteRune(utf8.RuneError)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// artGUnsafeRune reports a rune artGSafeLine replaces; a tab stays, as
// artDiffTabs expands it.
func artGUnsafeRune(r rune) bool {
	switch {
	case r == '\t':
		return false
	case r < 0x20, r >= 0x7f && r <= 0x9f:
		return true
	case r == 0x2028, r == 0x2029, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}
