package app

import (
	"testing"
	"unicode/utf8"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// In a bot room the @ picker lists the room's bots first, and picking one
// writes the plain "@slug " a room wakes a bot by (Discord: fan).
func TestCmpRefRoomBots(t *testing.T) {
	a := &App{draft: map[string]string{}}
	a.bots.rooms = []api.BotRoom{{ThreadID: "room1", Members: []api.BotRoomMember{
		{BotID: "b1", Slug: "ada", Name: "Ada", Enabled: true},
		{BotID: "b2", Slug: "bo", Name: "研究员", Enabled: true},
		{BotID: "b3", Slug: "off", Name: "Off", Enabled: false},
	}}}
	s := a.cmpRefS()

	slugs := func() []string {
		var out []string
		for _, c := range s.bots {
			out = append(out, c.ID)
		}
		return out
	}

	s.search = ""
	s.analyze()
	a.cmpRefRoomBots(s, "room1")
	if got := slugs(); len(got) != 2 || got[0] != "ada" || got[1] != "bo" {
		t.Fatalf("bare @ lists %v, want the enabled members ada, bo", got)
	}
	s.build()
	if len(s.flat) < 2 || s.flat[0].cand == nil || s.flat[0].cand.ID != "ada" {
		t.Fatalf("bots are not the first rows: %+v", s.flat)
	}

	for _, tc := range []struct{ q, want string }{{"AD", "ada"}, {"研究", "bo"}, {"b", "bo"}} {
		s.search = tc.q
		s.analyze()
		a.cmpRefRoomBots(s, "room1")
		if got := slugs(); len(got) != 1 || got[0] != tc.want {
			t.Fatalf("@%s lists %v, want %s", tc.q, got, tc.want)
		}
	}

	// A kind prefix searches that kind only; another thread has no bots.
	s.search = "file:ad"
	s.kinds = testSubagentKinds()
	s.analyze()
	a.cmpRefRoomBots(s, "room1")
	if len(s.bots) != 0 {
		t.Fatalf("@file: lists bots %v", slugs())
	}
	s.search = ""
	s.analyze()
	a.cmpRefRoomBots(s, "other")
	if len(s.bots) != 0 {
		t.Fatalf("a plain thread lists bots %v", slugs())
	}

	text := "hi @ad"
	next, at, ok := a.cmpRefInsert("room1", api.CmpRefCandidate{Kind: cmpRefBotKind, ID: "ada"}, text, utf8.RuneCountInString(text))
	if !ok || next != "hi @ada " || at != utf8.RuneCountInString("hi @ada ") {
		t.Fatalf("insert = %q at %d (%v)", next, at, ok)
	}
	if toks := s.toks["room1"]; len(toks) != 0 {
		t.Fatalf("a bot pick left a reference token %+v", toks)
	}
	if got := a.cmpRefMaterialize("room1", next); got != next {
		t.Fatalf("send turns %q into %q", next, got)
	}
}
