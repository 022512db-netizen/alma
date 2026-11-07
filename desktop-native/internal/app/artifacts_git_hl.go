package app

import (
	"strconv"
	"strings"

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
	b.WriteString(path)
	b.WriteByte(0)
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.text)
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
			out[i] = []ui.Span{{Text: artDiffTabs(lines[i].text), Color: pal[artRText]}}
			continue
		}
		sp := make([]ui.Span, 0, len(toks[i]))
		for _, r := range toks[i] {
			sp = append(sp, ui.Span{Text: r.text, Color: pal[r.role], Italic: r.role == artRComment})
		}
		out[i] = sp
	}
	if len(artGHL) > 512 {
		clear(artGHL)
	}
	artGHL[key] = out
	return out
}
