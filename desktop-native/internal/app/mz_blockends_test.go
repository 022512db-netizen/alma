package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestUserLinesKeepTheirBlocks(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"- milk\n- eggs\nthanks!", "- milk\n- eggs\n\nthanks!"},
		{"- milk\n  more milk\nthanks", "- milk\n  more milk\n\nthanks"},
		{"> quoted\nnot quoted", "> quoted\n\nnot quoted"},
		{"> a\n> b", "> a\n> b"},
		{"Title line\n---\nafter", "Title line\n\n---\nafter"},
		{"one\n--", "one\n\n--"},
		{"```\n- a\nb\n---\n```\nc", "```\n- a\nb\n---\n```\nc"},
		{"1. one\n2. two\nend", "1. one\n2. two\n\nend"},
		{"plain\nlines", "plain\nlines"},
	} {
		if got := mzBlockEnds(tc.in); got != tc.want {
			t.Errorf("mzBlockEnds(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	a, _ := liveApp()
	sent := "todo:\n- milk\n- eggs\nthanks!\nTitle line\n---\nafter rule\n> quoted\nnot quoted"
	a.handleEvent(ev("message_added", mustMsg("u1", "user", sent, 0)))
	tt := ui.NewTester(a.View, 1200, 900)
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	texts := strings.Join(tt.Texts(), "|")
	for _, bad := range []string{"eggs\nthanks!", "quoted\nnot quoted"} {
		if strings.Contains(texts, bad) {
			t.Errorf("a typed line joined the block above it (%q) in %q", bad, texts)
		}
	}
	for _, want := range []string{"thanks!\nTitle line", "not quoted"} {
		if !strings.Contains(texts, want) {
			t.Errorf("missing %q in %q", want, texts)
		}
	}
}
