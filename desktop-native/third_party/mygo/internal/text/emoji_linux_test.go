package text

import "testing"

// A line with an emoji is as tall as one without: Pango describes Noto
// Color Emoji at its bitmap strike's size (109px), which made the line
// 1.5 × 109 tall (tangcuyu, Linux).
func TestEmojiLineHeight(t *testing.T) {
	s := newSystem()
	for _, fam := range []string{"monospace", "system-ui"} {
		st := Style{Family: fam, Size: 13, LineHeight: 1.5}
		want := s.Layout(Params{Text: "abc 报表", Style: st}).Lines[0].Height
		for _, txt := range []string{"# 🖥️ ToDesk 报表", "ok ✅ done"} {
			l := s.Layout(Params{Text: txt, Style: st})
			if len(l.Lines) != 1 {
				t.Fatalf("%q %s: %d lines", txt, fam, len(l.Lines))
			}
			if h := l.Lines[0].Height; h != want {
				t.Errorf("%q %s: line height %v, want %v", txt, fam, h, want)
			}
			for _, g := range l.Lines[0].Glyphs {
				if g.Size != 13 {
					t.Errorf("%q %s: a glyph of size %v", txt, fam, g.Size)
				}
			}
		}
	}
}
