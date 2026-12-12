package threadshttp

import (
	"strings"
	"testing"
)

// G455: replyExcerpt cleans as shared/lib/messageReply.ts does, with
// JavaScript's \s and its multiline ^ (after \n, \r, U+2028, U+2029), and
// clips at 280 UTF-16 units.
func TestG455ReplyExcerpt(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"plain", "plain"},
		{"a <quote>q\nq</quote> b", "a b"},
		{"<appshot app=\"x\">\nshot</appshot>x", "x"},
		{"<picked-element sel=\"#a\">el</picked-element>y", "y"},
		{"<system-reminder>r</system-reminder>z", "z"},
		{"<think>t</think>ans", "ans"},
		{"ans<think>open", "ans"},
		{"hi @[Doc A](alma://file/1) and @[B](alma://x/y z)", "hi @Doc A and @[B](alma://x/y z)"},
		{"see\n```go\ncode\n```\nend", "see code end"},
		{"# Title\n> quote\n- a\n* b\n+ c\n12. d", "Title quote a b c d"},
		{"x\r- a\u2028## b\u2029> c", "x a b c"},
		{"x\v- a", "x - a"},                    // \v is not a line break
		{"    - four spaces", "- four spaces"}, // more than 3 leading spaces
		{"-a", "-a"},                           // no space after the marker
		{"- - a", "- a"},                       // one strip per line start
		{"#\n- a", "a"},                        // \s+ runs across the line break
		{"a\u00a0\u3000\ufeff b\t\fc", "a b c"},
		{"\u2028 lead", "lead"},
		{strings.Repeat("a", 280), strings.Repeat("a", 280)},
		{strings.Repeat("a", 281), strings.Repeat("a", 279) + "…"},
		{strings.Repeat("a", 277) + "😀bb", strings.Repeat("a", 277) + "😀…"},
		{strings.Repeat("a", 278) + "\u00a0\u3000" + strings.Repeat("b", 9), strings.Repeat("a", 278) + "…"},
		{strings.Repeat("😀", 140), strings.Repeat("😀", 140)},
	} {
		got, ok := replyExcerpt(c.in)
		if !ok || got != c.want {
			t.Errorf("replyExcerpt(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
	for _, in := range []string{
		strings.Repeat("a", 278) + "😀b", // the clip ends inside a surrogate pair
		"a\ufffd",                       // may stand for a lone surrogate
		"a\xffb",                        // not UTF-8
	} {
		if got, ok := replyExcerpt(in); ok {
			t.Errorf("replyExcerpt(%q) = %q in Go", in, got)
		}
	}
}
