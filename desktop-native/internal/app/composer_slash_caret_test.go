package app

import "testing"

// A "/" typed at a line's start or between words opens the picker for the
// word before the caret, not for the end of the whole draft (Discord:
// sukkk, 2026-11-29: after any text the picker showed "No prompts yet").
func TestCmpSlashCaretTrigger(t *testing.T) {
	for _, c := range []struct {
		text  string
		caret int
		ok    bool
		query string
	}{
		{"/", 1, true, ""},
		{"hello /", -1, true, ""},
		{"/hello", 1, true, ""},            // "/" typed before existing text
		{"hello /co world", 9, true, "co"}, // mid-text
		{"line one\n/ two", 10, true, ""},  // a line's start
		{"你好　/", -1, true, ""},             // after a full-width space
		{"hello/", -1, false, ""},          // inside a word
		{"a /b c", 6, false, ""},           // the caret is past the word
	} {
		head, _ := cmpSlashSplit(c.text, c.caret)
		m := cmpSlashTrigger.FindStringSubmatch(head)
		if (m != nil) != c.ok || m != nil && m[1] != c.query {
			t.Errorf("%q at %d: match=%v %q, want %v %q", c.text, c.caret, m != nil, m, c.ok, c.query)
		}
	}
}

func TestCmpSlashPickKeepsTail(t *testing.T) {
	a := New()
	pr := cmpSlashItem{kind: cmpSlashPrompt, id: "p", name: "tr", content: "Translate:"}
	got, at := a.cmpSlashPick("", pr, "/ the text", 1, func(string) bool { return false })
	if want := "Translate: the text"; got != want {
		t.Fatalf("pick = %q, want %q", got, want)
	}
	if at != len("Translate:") {
		t.Fatalf("caret = %d", at)
	}
	var sent string
	got, at = a.cmpSlashPick("", pr, "intro /tr the text", 9, func(s string) bool { sent = s; return true })
	if got != "" || at != 0 || sent != "intro Translate: the text" {
		t.Fatalf("submit pick = %q %d, sent %q", got, at, sent)
	}
}
