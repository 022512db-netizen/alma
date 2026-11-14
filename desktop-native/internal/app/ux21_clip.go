package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// clipChars is s cut to at most n characters as they are seen: whole
// graphemes, so a cut never leaves half of 👍🏽, a family or a flag, or
// the middle of a CJK character's bytes.
func clipChars(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	end, k := 0, 0
	for _, g := range herdr.Graphemes(s) {
		if k == n {
			return s[:end], true
		}
		end += len(g)
		k++
	}
	return s, false
}
