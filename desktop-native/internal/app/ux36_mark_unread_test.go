package app

import "testing"

func TestUx36MarkUnread(t *testing.T) {
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}}
	a.current = "open"
	a.ux36SetUnread([]string{"a", "b"}, true)
	if !a.unread["a"] || !a.unread["b"] || !a.ux36AllUnread([]string{"a", "b"}) {
		t.Fatalf("not marked: %v", a.unread)
	}
	if a.ux36AllUnread([]string{"a", "c"}) || a.ux36AllUnread(nil) {
		t.Fatal("c is read; nothing is not all unread")
	}
	a.ux36SetUnread([]string{"a"}, false)
	if a.unread["a"] || !a.unread["b"] {
		t.Fatalf("mark read: %v", a.unread)
	}
	// The open thread keeps the dot until another is opened.
	a.ux36SetUnread([]string{"open"}, true)
	if ux36Held != "open" || !a.unread["open"] {
		t.Fatalf("held %q", ux36Held)
	}
	a.openThread("")
	if ux36Held != "" {
		t.Fatalf("opening a thread clears the hold, got %q", ux36Held)
	}
	if got := ux36Label(true, 3); got == ux36Label(false, 3) || got == ux36Label(true, 1) {
		t.Fatalf("labels: %q", got)
	}
}
