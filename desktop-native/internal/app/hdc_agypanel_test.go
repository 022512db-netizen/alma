package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcAgyTookTurn(t *testing.T) {
	u := func(id string) herdr.ChatItem { return herdr.ChatItem{ID: id, Kind: herdr.KindUser} }
	reply := herdr.ChatItem{ID: "a1", Kind: herdr.KindAssistant}
	old := []herdr.ChatItem{u("u1"), reply}
	for name, c := range map[string]struct {
		before, after string
		now           []herdr.ChatItem
		want          bool
	}{
		"idle, nothing new":              {"idle", "idle", old, false},
		"a turn started":                 {"idle", "working", old, true},
		"at work before too":             {"working", "working", append(old[:2:2], herdr.ChatItem{ID: "a2", Kind: herdr.KindTool}), false},
		"the message is in the chat":     {"working", "working", append(old[:2:2], u("u2")), true},
		"older messages were loaded":     {"idle", "idle", append([]herdr.ChatItem{u("u0")}, old...), false},
		"an echo of the chat's own only": {"idle", "idle", append(old[:2:2], herdr.ChatItem{ID: "e", Kind: herdr.KindUser, OnTerminal: true}), false},
	} {
		if got := hdcAgyTookTurn(c.before, c.after, old, c.now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
