package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// w2DiffHLEntry is one diff's highlighted lines for one mode.
type w2DiffHLEntry struct {
	dark  bool
	spans [][]ui.Span
	gen   int // x2_codetheme.go
}

// w2DiffHLCache caches WorkspaceDiffViewer's useDiffHighlight per diff.
// The diffs themselves are cached per change (artDiffState.diffs), so a
// diff's pointer is a stable key.
var w2DiffHLCache = map[*artDiffResult]w2DiffHLEntry{}

// w2DiffHighlight is useDiffHighlight + DiffLines' lookup: the old and
// new sides are tokenized each as its own snippet (shiki's
// highlightLines with the file's language), and every diff line takes
// the coloured tokens of its source line — removed lines from the old
// side, added and unchanged ones from the new side (computeLineDiff's
// source/index).
func w2DiffHighlight(d *artDiffResult, path, oldS, newS string, dark bool) [][]ui.Span {
	if e, ok := w2DiffHLCache[d]; ok && e.dark == dark && e.gen == x2CodeGen(dark) {
		return e.spans
	}
	pal := x2CodePal(dark) // x2_codetheme.go: the base46 scheme's colours
	lang := editor.LanguageFor(path)
	oldT := artTokenize(lang, oldS)
	newT := artTokenize(lang, newS)
	out := make([][]ui.Span, len(d.lines))
	oi, ni := 0, 0
	for i, l := range d.lines {
		var toks [][]artTok
		var idx int
		switch l.kind {
		case artGDel:
			toks, idx = oldT, oi
			oi++
		case artGAdd:
			toks, idx = newT, ni
			ni++
		default: // unchanged: a line of both sides
			toks, idx = newT, ni
			oi++
			ni++
		}
		if idx >= len(toks) || len(toks[idx]) == 0 {
			text := artDiffTabs(l.text)
			if text == "" {
				text = " "
			}
			out[i] = []ui.Span{{Text: text, Color: pal[artRText]}}
			continue
		}
		sp := make([]ui.Span, 0, len(toks[idx]))
		for _, r := range toks[idx] {
			sp = append(sp, ui.Span{Text: r.text, Color: pal[r.role], Italic: r.role == artRComment})
		}
		out[i] = sp
	}
	if len(w2DiffHLCache) > 256 {
		clear(w2DiffHLCache)
	}
	w2DiffHLCache[d] = w2DiffHLEntry{dark: dark, spans: out, gen: x2CodeGen(dark)}
	return out
}

// w2DiffSides is the old and new text a diff row was computed from.
func w2DiffSides(ch *artDiffChange) (string, string) {
	if ch.Type == "edit" {
		return ch.OldString, ch.NewString
	}
	if ch.PreviousContent != nil {
		return *ch.PreviousContent, ch.Content
	}
	return "", ch.Content
}
