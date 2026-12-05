package providers

import "strings"

// SplitAPIKeys is multi-key-fetch.ts's splitApiKeys: a key field may hold
// several keys, separated by commas or new lines (yetone/alma-releases#894),
// tried in turn by Node's networkFetch. Blanks and repeats are dropped.
func SplitAPIKeys(v string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		k := strings.TrimSpace(part)
		if k == "" {
			continue
		}
		dup := false
		for _, o := range out {
			if o == k {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, k)
		}
	}
	return out
}

// MultipleAPIKeys reports whether a key field holds more than one key.
func MultipleAPIKeys(v string) bool { return len(SplitAPIKeys(v)) > 1 }

// PrimaryAPIKey is the first key of a key field: what a caller that does
// not try the others sends.
func PrimaryAPIKey(v string) string {
	if ks := SplitAPIKeys(v); len(ks) > 0 {
		return ks[0]
	}
	return v
}
