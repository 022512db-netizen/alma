package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// ux57: a pane left and gone back to gets its own store back, with what
// it had loaded; the oldest left past ux57Max start over.
func TestUx57KeepsLeftChats(t *testing.T) {
	s := &hdcState{panes: map[string]*hdcPaneSt{}}
	b := herdr.NewChatBackend("local", "http://127.0.0.1:1")
	other := herdr.NewChatBackend("remote", "http://127.0.0.1:2")
	p1 := s.ux57Take(b, "p1")
	s.ux57Keep(p1)
	if got := s.ux57Take(other, "p1"); got == p1 {
		t.Fatal("another computer's pane took p1's store")
	}
	if got := s.ux57Take(b, "p1"); got != p1 {
		t.Fatal("p1's store was not kept")
	}
	if len(s.kept) != 0 {
		t.Fatalf("taken store still kept: %d", len(s.kept))
	}
	s.ux57Keep(p1)
	for i := 0; i < ux57Max; i++ {
		s.ux57Keep(herdr.NewChatStore(b, "q"+itoa(i)))
	}
	if got := s.ux57Take(b, "p1"); got == p1 {
		t.Fatal("the oldest store outlived the cap")
	}
	if len(s.kept) != ux57Max {
		t.Fatalf("kept %d", len(s.kept))
	}
}
