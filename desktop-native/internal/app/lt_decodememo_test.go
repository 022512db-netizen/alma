package app

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// A large output decodes once: later frames get the kept result, and a
// different output of the same length is not mistaken for it.
func TestLtDecodeOnce(t *testing.T) {
	raw := json.RawMessage(`"` + strings.Repeat("a", 8<<10) + `"`)
	n := 0
	f := func() string { n++; return "x" }
	for range 3 {
		ltDecodeOnce(raw, "t", f)
	}
	if n != 1 {
		t.Fatalf("decoded %d times, want 1", n)
	}
	other := json.RawMessage(`"` + strings.Repeat("b", 8<<10) + `"`)
	if ltDecodeOnce(other, "t", func() string { return "y" }) != "y" {
		t.Fatal("a different output got the kept result")
	}
	small := json.RawMessage(`"hi"`)
	ltDecodeOnce(small, "t", f)
	ltDecodeOnce(small, "t", f)
	if n != 3 {
		t.Fatalf("a small output was kept (%d decodes)", n)
	}
}

func TestMsgBashTail(t *testing.T) {
	if s, cut := msgBashTail("short"); s != "short" || cut != 0 {
		t.Fatalf("short output cut: %q %d", s, cut)
	}
	out := strings.Repeat("中文 line ✓\n", 20000)
	s, cut := msgBashTail(out)
	if cut == 0 || cut+len(s) != len(out) || len(s) > msgBashMax {
		t.Fatalf("cut %d, shown %d of %d", cut, len(s), len(out))
	}
	if !utf8.ValidString(s) || !strings.HasPrefix(s, "中文") {
		t.Fatalf("tail does not start at a line: %q", s[:20])
	}
	one := strings.Repeat("é", 100<<10) // no newline: a rune start
	if s, _ := msgBashTail(one); !utf8.ValidString(s) {
		t.Fatal("tail split a rune")
	}
}
