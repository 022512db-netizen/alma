package markdown

import (
	"strings"
	"unicode/utf8"
)

// A code block shows a tab as the spaces to the next tab stop, every
// codeTab columns, as an editor does: text laid out draws a tab as
// nothing, and Go's tab-indented code lost its indentation (alma patch).
// Copying gives the tabs back.
const codeTab = 4

// expandTabsFrom returns s with its tabs as spaces, its first rune at
// column col, and the column after it.
func expandTabsFrom(s string, col int) (string, int) {
	if !strings.Contains(s, "\t") {
		return s, col + utf8.RuneCountInString(s)
	}
	var b strings.Builder
	for _, r := range s {
		if r == '\t' {
			n := codeTab - col%codeTab
			b.WriteString("    "[:n])
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String(), col
}

// codeWidth returns the runes line shows as.
func codeWidth(line string) int {
	_, n := expandTabsFrom(line, 0)
	return n
}

// codeRune returns the rune of line that shown rune r is in, or that ends
// the selection at r when end: a tab partly selected is selected.
func codeRune(line string, r int, end bool) int {
	col, k := 0, 0
	for _, c := range line {
		w := 1
		if c == '\t' {
			w = codeTab - col%codeTab
		}
		if r < col+w {
			if end && r > col {
				return k + 1
			}
			return k
		}
		col += w
		k++
	}
	return k
}
