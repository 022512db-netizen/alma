package app

import (
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

// z6CapBox is one collectRedactionCandidates element: a box and whether
// it stands for one of the selector's tags wherever it is (a marked
// block: p/li/pre/blockquote/td, and the sidebar's and title strip's
// p/h1), as opposed to loose text whose tag native views do not carry.
type z6CapBox struct {
	r     ui.Rect
	block bool
}

// z6CapBoxes are x2CapBoxes with origin's per-element checks: a block or
// a text needs at least three characters of text (textContent.trim(),
// counted in UTF-16 units), a textarea a value with something besides
// space; a single-line input is no candidate (the selector has no input),
// and neither is a button's label or the text in one (no p/h* there).
// Images need no text.
func z6CapBoxes(c *ui.Context) []z6CapBox {
	texts := c.CapTextBoxes()
	blocks, skips := c.BlockBoxes()
	var out []z6CapBox
	for _, b := range blocks {
		var sb strings.Builder
		for _, t := range texts {
			if !t.Field && x2CapInAny(t.Rect, []ui.Rect{b}) {
				sb.WriteString(t.Text)
			}
		}
		if z6CapTextOK(sb.String()) {
			out = append(out, z6CapBox{b, true})
		}
	}
	for _, r := range c.ImageBoxes() {
		out = append(out, z6CapBox{r: r})
	}
	for _, t := range texts {
		switch {
		case t.Field && !t.Multiline:
			continue
		case t.Field:
			if strings.TrimSpace(t.Text) == "" {
				continue
			}
		case t.InControl || !z6CapTextOK(t.Text):
			continue
		}
		if !x2CapInAny(t.Rect, skips) && !x2CapHoldsAny(t.Rect, blocks) {
			out = append(out, z6CapBox{r: t.Rect})
		}
	}
	return out
}

// z6CapTextOK is textContent.trim().length >= 3.
func z6CapTextOK(s string) bool {
	return len(utf16.Encode([]rune(strings.TrimSpace(s)))) >= 3
}
