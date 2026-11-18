package refs

import (
	"strings"
	"testing"
)

// The expected values are core.ts sanitizeReferenceLabel's.
func TestSanitizeReferenceLabel(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", "untitled"},
		{" [ ]() \t", "untitled"},
		{"a [b](c)\r\n\td", "a b c d"},
		{"x 　y", "x y"},
		{strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{strings.Repeat("a", 81), strings.Repeat("a", 79) + "…"},
		{strings.Repeat("a", 78) + " bcd", strings.Repeat("a", 78) + "…"},
		{strings.Repeat("a", 77) + "😀xyz", strings.Repeat("a", 77) + "😀…"},
	} {
		got, ok := sanitizeReferenceLabel(c.in)
		if !ok || got != c.want {
			t.Errorf("%q = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
	if _, ok := sanitizeReferenceLabel(strings.Repeat("a", 78) + "😀tail"); ok {
		t.Error("a cut through a surrogate pair: want a decline")
	}
}

// CORRECTION_HINTS is /…/i without u: ASCII letters fold, nothing else.
func TestCorrectionHints(t *testing.T) {
	for in, want := range map[string]bool{
		"好的，继续":                false,
		"这里不对":                 true,
		"Should Be weekly":     true,
		"ACTUALLY no":          true,
		"re do":                false,
		"ſhould be":            false, // U+017F does not fold to s without u
		"use Kelvin":           false,
		"change it to monthly": true,
	} {
		if got := hasCorrectionHint(in); got != want {
			t.Errorf("%q = %v, want %v", in, got, want)
		}
	}
}
