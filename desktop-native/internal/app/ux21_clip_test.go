package app

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A cut keeps whole characters: CJK bytes, skin tones, families and flags.
func TestUx21ClipChars(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want string
		cut  bool
	}{
		{"hello", 10, "hello", false},
		{"hello", 3, "hel", true},
		{"你好世界", 2, "你好", true},
		{"ok👍🏽", 3, "ok👍🏽", false},
		{"ok👍🏽!", 3, "ok👍🏽", true},
		{"a👨‍👩‍👧b", 2, "a👨‍👩‍👧", true},
		{"🇯🇵🇨🇳", 1, "🇯🇵", true},
	} {
		got, cut := clipChars(tc.s, tc.n)
		if got != tc.want || cut != tc.cut || !utf8.ValidString(got) {
			t.Errorf("clipChars(%q, %d) = %q %v, want %q %v", tc.s, tc.n, got, cut, tc.want, tc.cut)
		}
	}
	if got := stashSnippetOf(strings.Repeat("👍🏽", 100)); !strings.HasSuffix(got, "👍🏽…") {
		t.Errorf("stash snippet ends %q", got[len(got)-12:])
	}
}
