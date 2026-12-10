package threadshttp

import "os"

// G259: a stored \uD8xx\uDCxx escape pair (an emoji a tool or an older
// writer escaped) reads in Go. JSON.parse and jsonx decode a well-formed
// pair to the same character and both serializers write it back raw, so
// only a lone surrogate (which JSON.parse keeps and jsonx replaces with
// U+FFFD) is Node's. Kill switch ALMA_NODE_SURROGATE_PAIRS=1: any
// surrogate escape is Node's, as before.

// loneSurrogateEscape reports a JSON text holding a \u escape of a lone
// surrogate: a low one, or a high one not followed by a low one. An
// escaped backslash (\\) is skipped, so \\ud800 is plain text. \U, which no
// JSON parser takes, still counts, as surrogateEscape counts it.
func loneSurrogateEscape(s string) bool {
	if os.Getenv("ALMA_NODE_SURROGATE_PAIRS") == "1" {
		return surrogateEscape.MatchString(s)
	}
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		switch s[i+1] {
		case 'u':
		case 'U':
			if r, ok := hex4At(s, i+2); ok && r >= 0xD800 && r <= 0xDFFF {
				return true
			}
			i++
			continue
		default:
			i++
			continue
		}
		r, ok := hex4At(s, i+2)
		switch {
		case !ok:
			i++
		case r >= 0xDC00 && r <= 0xDFFF:
			return true
		case r >= 0xD800 && r <= 0xDBFF:
			if i+7 >= len(s) || s[i+6] != '\\' || s[i+7] != 'u' {
				return true
			}
			if r2, ok := hex4At(s, i+8); !ok || r2 < 0xDC00 || r2 > 0xDFFF {
				return true
			}
			i += 11
		default:
			i += 5
		}
	}
	return false
}

// hex4At is the four hex digits at s[i:], as a code unit.
func hex4At(s string, i int) (rune, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	var r rune
	for _, c := range []byte(s[i : i+4]) {
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return r, true
}
