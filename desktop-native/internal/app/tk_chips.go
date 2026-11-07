package app

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Atomic token chips: prompt-input's badge overlay. A <skill> token is
// "bg-primary/10 ring-1 ring-primary/25 rounded-[3px]" with its "<" and
// ">" transparent, a Wand2 (0.62em, primary/85) over the "<" and the name
// in primary; the "<" carries mr-0.38em and the ">" -ml-0.38em, which
// TextRange.Spacing reproduces. A reference token is "bg-foreground/[0.06]
// ring-1 ring-foreground/15 rounded-[3px]" with the "@" transparent under
// its kind icon (0.7em, foreground/70) and the label in foreground/90.

const tkChipNudge = 0.38 * 13 // 0.38em at the composer's 13px text

// tkClear is a colour that hides a glyph (A == 0 means "unset" to a range).
var tkClear = ui.Color{A: 1}

// tkSkillChipRanges appends the ranges of one skill token, runes st..en.
func tkSkillChipRanges(out []ui.TextRange, st, en int, p *theme.Palette) []ui.TextRange {
	if en-st < 3 {
		return append(out, ui.TextRange{Start: st, End: en, Color: p.Primary, Weight: 500})
	}
	return append(out,
		ui.TextRange{Start: st, End: st + 1, Color: tkClear, Spacing: tkChipNudge},
		ui.TextRange{Start: st + 1, End: en - 1, Color: p.Primary, Weight: 500},
		ui.TextRange{Start: en - 1, End: en, Color: tkClear, Spacing: -tkChipNudge})
}

// tkRefChipRanges appends the ranges of one reference token, runes st..en.
func tkRefChipRanges(out []ui.TextRange, st, en int, p *theme.Palette) []ui.TextRange {
	return append(out,
		ui.TextRange{Start: st, End: st + 1, Color: tkClear},
		ui.TextRange{Start: st + 1, End: en, Color: p.Foreground.Alpha(0.9), Weight: 500})
}

// tkChipBoxes is the chips of the draft, found again only when the text,
// the token tables or the theme change. It runs after cmpTokenRanges and
// cmpRefRanges, whose caches it reads.
func (a *App) tkChipBoxes(key, text string, p *theme.Palette) []ui.TextBox {
	s := &a.tk
	nTok, nRef := 0, 0
	if strings.Contains(text, "<") && a.cmp.tokText == text {
		nTok = len(a.cmp.tokRanges)
	}
	if strings.Contains(text, "@") && a.cmp.refs != nil && a.cmp.refText == text && a.cmp.refKey == key {
		nRef = len(a.cmp.refSegs)
	}
	if nTok == 0 && nRef == 0 {
		return nil
	}
	if s.chipText == text && s.chipKey == key && s.chipTok == nTok && s.chipRef == nRef && s.chipPal == p {
		return s.chipBoxes
	}
	s.chipText, s.chipKey, s.chipTok, s.chipRef, s.chipPal = text, key, nTok, nRef, p
	s.chipBoxes = s.chipBoxes[:0]
	rs := a.cmp.tokRanges[:nTok]
	for i := 0; i+2 < len(rs); i += 3 {
		if rs[i].Spacing == 0 {
			continue
		}
		s.chipBoxes = append(s.chipBoxes, ui.TextBox{
			Start: rs[i].Start, End: rs[i+2].End,
			Background: p.Primary.Alpha(0.10), Ring: p.Primary.Alpha(0.25), Radius: 3,
			Icon: cmpWand2, IconColor: p.Primary.Alpha(0.85), IconSize: 0.62 * 13, IconAt: 0.52,
		})
	}
	for _, g := range a.cmp.refSegs[:nRef] {
		st := utf8.RuneCountInString(text[:g.start])
		en := st + utf8.RuneCountInString(text[g.start:g.end])
		s.chipBoxes = append(s.chipBoxes, ui.TextBox{
			Start: st, End: en,
			Background: p.Foreground.Alpha(0.06), Ring: p.Foreground.Alpha(0.15), Radius: 3,
			Icon: cmpRefIcon(g.tok.kind), IconColor: p.Foreground.Alpha(0.7), IconSize: 0.7 * 13, IconAt: 0.5,
		})
	}
	return s.chipBoxes
}
