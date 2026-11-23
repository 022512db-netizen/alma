package text

// Emoji sequences whose first rune is a text character: a keycap (a digit,
// '#' or '*', U+FE0F, then U+20E3, as 1️⃣) and a text-default character
// asked for in emoji presentation by U+FE0F (©️, ❤️). A font fallback that
// picks fonts rune by rune draws the first rune in the text font, which
// has it, and the rest in another: DirectWrite drew 1️⃣ as a "1" with a
// box (U+20E3 of a symbol font) over it. The whole sequence goes to the
// emoji font instead (dwrite's typeset).

// emojiSeqs returns the [start, end) rune ranges of those sequences.
func emojiSeqs(text []rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		r := text[i]
		if r < 0x20 || r == 0xfe0f || r == 0x20e3 {
			continue
		}
		j := i + 1
		if j < len(text) && text[j] == 0xfe0f {
			j++
		}
		keycap := r == '#' || r == '*' || (r >= '0' && r <= '9')
		switch {
		case keycap && j < len(text) && text[j] == 0x20e3:
			j++
		case keycap:
			// A digit and U+FE0F alone is a digit.
			continue
		case j == i+2:
			// X U+FE0F.
		default:
			continue
		}
		out = append(out, [2]int{i, j})
		i = j - 1
	}
	return out
}
