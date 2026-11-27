package app

import "testing"

func TestMenusNewChatLink(t *testing.T) {
	a := New()
	a.current = "t1"
	a.draft["t1"] = "keep"
	a.menusDeliverLink("alma://new?prompt=" + "Summarize%20today%E2%80%99s%20inbox")
	if a.current != "" {
		t.Fatalf("current = %q, want the new chat", a.current)
	}
	if got := a.draft[""]; got != "Summarize today’s inbox" {
		t.Fatalf("draft = %q", got)
	}
	if a.draft["t1"] != "keep" {
		t.Fatal("the open chat's draft is untouched")
	}
	if a.cmp.refFocus == nil || *a.cmp.refFocus != "" || a.cmp.caret != len([]rune("Summarize today’s inbox")) {
		t.Fatal("the composer takes focus with the caret at the end")
	}
	if a.generating[""] || a.cmp.submitting {
		t.Fatal("a link never sends")
	}

	b := New()
	b.menusDeliverLink("alma://chat/new")
	if b.draft[""] != "" || b.cmp.refFocus != nil {
		t.Fatal("no prompt: just a new chat")
	}
}
