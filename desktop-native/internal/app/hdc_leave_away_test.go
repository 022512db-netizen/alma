package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// An agent's chat is followed while its page shows, and no longer: gone to
// an Alma chat, home or a board, its stream closed only when another agent
// was opened (Discord: zkydoit).
func TestHdcLeavesTheChatWhenItsPageGoes(t *testing.T) {
	open := func(a *App) *herdr.ChatStore {
		s := a.hdcSt()
		s.key = "local:p1"
		s.store = herdr.NewChatStore(herdr.NewChatBackend("local", "http://127.0.0.1:1"), "p1")
		return s.store
	}
	for _, tc := range []struct {
		name string
		to   func(a *App)
		left bool
	}{
		{"its page", func(a *App) { a.current, a.cv.page = "", herdr.PaneRoute("local", "p1") }, false},
		{"an Alma chat", func(a *App) { a.current, a.cv.page = "t1", "" }, true},
		{"home", func(a *App) { a.current, a.cv.page = "", "" }, true},
		{"the boards", func(a *App) { a.current, a.cv.page = "", bdRoute }, true},
	} {
		a := New()
		t.Cleanup(a.Close)
		st := open(a)
		tc.to(a)
		a.hdcLeaveAway()
		s := a.hdcSt()
		if left := s.store == nil; left != tc.left {
			t.Errorf("%s: left = %v, want %v", tc.name, left, tc.left)
		}
		if tc.left && (len(s.kept) != 1 || s.kept[0] != st || s.key != "") {
			t.Errorf("%s: the chat left was not kept for going back", tc.name)
		}
	}
}
