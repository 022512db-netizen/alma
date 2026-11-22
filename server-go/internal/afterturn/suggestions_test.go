package afterturn

import (
	"reflect"
	"testing"
)

func TestSanitizeSuggestions(t *testing.T) {
	src := "I can: 1. Add tests 2. Fix the bug. Which would you prefer? Or `run npm`, cd /tmp, 选择 A 还是 B？"
	for _, c := range []struct {
		in   []any
		want []string
	}{
		{[]any{"Add tests", " Fix the bug ", "add TESTS", 3, "Nope"}, []string{"Add tests", "Fix the bug"}},
		{[]any{"Add tests"}, nil}, // fewer than two
		{[]any{"Add tests", "run npm"}, []string{"Add tests", "run npm"}},
		{[]any{"Add tests", "Remove tests"}, nil},       // not in the source
		{[]any{"Add tests", "`run npm`", "(Add)"}, nil}, // backtick and parens look like code
		{[]any{"Add tests", "选择 A"}, []string{"Add tests", "选择 A"}},
		{[]any{"Add tests", "cd /tmp"}, nil},
		{[]any{"Fix-the bug!", "add-tests"}, []string{"Fix-the bug!", "add-tests"}},
	} {
		got := sanitizeSuggestions(src, c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLooksLikeCode(t *testing.T) {
	for in, want := range map[string]bool{
		"（选项）甲":    false,
		"a (b)":    true,
		"/usr":     true,
		`a\\b`:     true,
		"../x":     true,
		"a..b":     false,
		"...\\":    true,
		"git push": true,
		"git x":    true,
		"gitx":     false,
		"Yes":      false,
		"x `y`":    true,
		"npm":      false,
	} {
		if got := looksLikeCode(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestNormalizeAndTail(t *testing.T) {
	if got := normalizeForComparison("Hello, World! ¥5 — ok"); got != "helloworld5ok" {
		t.Fatal(got)
	}
	if s, ok := u16tail(u16("a😀b"), 2); ok || s != "" {
		t.Fatal("split pair", s, ok)
	}
	if s, ok := u16tail(u16("a😀b"), 3); !ok || s != "😀b" {
		t.Fatal(s, ok)
	}
}
