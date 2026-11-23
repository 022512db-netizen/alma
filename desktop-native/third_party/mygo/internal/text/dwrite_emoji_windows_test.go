//go:build windows && (amd64 || arm64)

package text

import (
	"strings"
	"testing"
)

// A keycap and X U+FE0F are drawn whole in the emoji font: before, 1️⃣ was
// a "1" in the text font with U+20E3 of another font, a box, over it.
func TestKeycapEmojiFont(t *testing.T) {
	e, err := newDWrite()
	if err != nil {
		t.Skip(err)
	}
	if !e.hasSystem(dwEmojiFamily) {
		t.Skip("no Segoe UI Emoji")
	}
	for _, s := range []string{"1️⃣ 這個", "中 2️⃣ x", "#️⃣", "❤️ ok"} {
		text := []rune(s)
		seq := emojiSeqs(text)[0]
		var fams []string
		glyphs := 0
		for _, line := range e.shape(text, Style{Size: 16, Lang: "zh-CN"}, nil, 1000, false, false) {
			for _, r := range line.runs {
				for _, g := range r.glyphs {
					if g.Cluster >= seq[0] && g.Cluster < seq[1] {
						glyphs++
						fams = append(fams, faceFamily(e, r.font.native))
					}
				}
			}
		}
		t.Logf("%q: %d glyphs, fonts %q", s, glyphs, fams)
		if glyphs != 1 || !strings.HasPrefix(fams[0], dwEmojiFamily) {
			t.Errorf("%q: the sequence is %d glyphs in %q, want one in %s", s, glyphs, fams, dwEmojiFamily)
		}
	}
}
