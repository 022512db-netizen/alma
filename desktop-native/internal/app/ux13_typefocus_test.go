package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Typing or pasting with the focus out of the composer goes to it.
func TestUx13TypeToFocus(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	a.handleEvent(ev("message_added", mustMsg("m1", "user", "hello", 0)))
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	a.draft[id] = "draft "
	if err := tt.Click("hello"); err != nil { // into the messages, away from the composer
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Focused("Type a message...") {
		t.Fatal("the click left the composer focused")
	}
	tt.Type("x")
	tt.Frame()
	tt.Frame()
	if a.draft[id] != "draft x" {
		t.Fatalf("typed: draft = %q", a.draft[id])
	}
	tt.Type("y") // the composer has the focus now
	tt.Frame()
	if a.draft[id] != "draft xy" {
		t.Fatalf("typed again: draft = %q", a.draft[id])
	}
	if err := tt.Click("hello"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.SetClipboard(" pasted")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	if a.draft[id] != "draft xy pasted" {
		t.Fatalf("pasted: draft = %q", a.draft[id])
	}
}
