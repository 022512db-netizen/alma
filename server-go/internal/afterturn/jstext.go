package afterturn

// JS string semantics the ported pipelines read with: UTF-16 lengths and
// slices, String.prototype.toLowerCase.

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

// u16 is s as UTF-16 code units (JS string indices).
func u16(s string) []uint16 { return utf16.Encode([]rune(s)) }

// u16tail is the string of units.slice(-n); ok is false when the cut
// splits a surrogate pair (JS keeps a lone surrogate Go cannot hold).
func u16tail(units []uint16, n int) (string, bool) {
	if len(units) > n {
		units = units[len(units)-n:]
		if utf16.IsSurrogate(rune(units[0])) && units[0] >= 0xdc00 {
			return "", false
		}
	}
	return string(utf16.Decode(units)), true
}

// jsLower is String.prototype.toLowerCase: the simple mappings, U+0130's
// special casing and the final-sigma rule.
func jsLower(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		switch r {
		case 0x130:
			b.WriteString("i̇")
		case 0x3a3:
			if finalSigma(rs, i) {
				b.WriteRune(0x3c2)
			} else {
				b.WriteRune(0x3c3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func isCaseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', '^', '`', 0xb7, 0x387, 0x55f, 0x5f4, 0x2018, 0x2019, 0x2024, 0x2027, 0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

func finalSigma(rs []rune, i int) bool {
	before := false
	for j := i - 1; j >= 0; j-- {
		if isCaseIgnorable(rs[j]) {
			continue
		}
		before = isCased(rs[j])
		break
	}
	if !before {
		return false
	}
	for j := i + 1; j < len(rs); j++ {
		if isCaseIgnorable(rs[j]) {
			continue
		}
		return !isCased(rs[j])
	}
	return true
}

// u16string is the string of whole UTF-16 units.
func u16string(units []uint16) string { return string(utf16.Decode(units)) }

// u16head is s.slice(0, n); ok is false when the cut splits a pair.
func u16head(s string, n int) (string, bool) {
	units := u16(s)
	if len(units) <= n {
		return s, true
	}
	head := units[:n]
	if last := head[n-1]; last >= 0xd800 && last < 0xdc00 {
		return u16string(head[:n-1]), false
	}
	return u16string(head), true
}
