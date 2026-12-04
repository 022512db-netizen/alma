package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcXmasFind(t *testing.T) {
	u := func(id, s string) herdr.ChatItem { return herdr.ChatItem{ID: id, Kind: herdr.KindUser, Text: s} }
	r := func(id, s string) herdr.ChatItem { return herdr.ChatItem{ID: id, Kind: herdr.KindAssistant, Text: s} }
	for _, tc := range []struct {
		name  string
		items []herdr.ChatItem
		on    bool
		at    string
	}{
		{"none", []herdr.ChatItem{u("1", "fix the build"), r("2", "Done.")}, false, ""},
		{"user greets", []herdr.ChatItem{r("0", "Hi"), u("1", "Merry Christmas!"), r("2", "Thanks, you too")}, true, "2"},
		{"agent greets", []herdr.ChatItem{u("1", "hi"), r("2", "Hello — and merry  xmas 🎄")}, true, "2"},
		{"chinese", []herdr.ChatItem{u("1", "圣诞快乐"), {ID: "t", Kind: herdr.KindTool}, r("3", "圣诞快乐！")}, true, "3"},
		{"japanese", []herdr.ChatItem{u("1", "メリークリスマス")}, true, ""},
		{"reply still streaming", []herdr.ChatItem{u("1", "Merry Christmas"), {ID: "2", Kind: herdr.KindAssistant, Text: "Merry", Streaming: true}}, true, ""},
		{"word inside another", []herdr.ChatItem{u("1", "summerry christmasy"), r("2", "ok")}, false, ""},
		{"thinking does not count", []herdr.ChatItem{{ID: "1", Kind: herdr.KindThinking, Text: "merry christmas"}, r("2", "ok")}, false, ""},
	} {
		on, at := hdcXmasFind(tc.items)
		if on != tc.on || at != tc.at {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", tc.name, on, at, tc.on, tc.at)
		}
	}
}
