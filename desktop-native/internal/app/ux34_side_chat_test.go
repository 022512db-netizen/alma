package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx34SideCommand(t *testing.T) {
	for in, want := range map[string]string{
		"/side":               "",
		"/side why is this?":  "why is this?",
		"  /SIDE  ok\nmore  ": "ok\nmore",
		"/btw what's this?":   "what's this?",
		"/BTW":                "",
	} {
		if q, ok := ux34SideCommand(in); !ok || q != want {
			t.Errorf("%q: got %q %v, want %q", in, q, ok, want)
		}
	}
	for _, in := range []string{"/sidebar", "ask /side", "/sides x", "/btwx", "by the way /btw", ""} {
		if _, ok := ux34SideCommand(in); ok {
			t.Errorf("%q read as /side", in)
		}
	}
}

func ux34Msg(id, role, text string) api.Message {
	m := api.Message{ID: id}
	m.Message.Role = role
	if text != "" {
		m.Message.Parts = []api.Part{{Type: "text", Text: text}}
	}
	return m
}

func TestUx34Transcript(t *testing.T) {
	text, q, last := ux34Transcript([]api.Message{
		ux34Msg("u1", "user", " what is X? "),
		ux34Msg("a1", "assistant", "X is Y."),
		ux34Msg("a2", "assistant", ""),
	})
	if text != "User: what is X?\n\nAssistant: X is Y." || q != "what is X?" || last != "a1" {
		t.Fatalf("got %q %q %q", text, q, last)
	}
	if text, _, _ := ux34Transcript(nil); text != "" {
		t.Fatalf("empty: %q", text)
	}
}

func TestUx34AddedAndNesting(t *testing.T) {
	ux34Sides = map[string]*ux34Side{"side": {Parent: "main", Base: 2}}
	defer func() { ux34Sides = nil }()
	a := &App{states: map[string]*threadState{}}
	a.states["side"] = &threadState{id: "side", data: &api.ThreadWithMessages{Messages: []api.Message{
		ux34Msg("u0", "user", "hi"), ux34Msg("a0", "assistant", "hello"),
	}}}
	if got := a.ux34Added("side"); len(got) != 0 {
		t.Fatalf("copied history counted as added: %d", len(got))
	}
	d := a.states["side"].data
	d.Messages = append(d.Messages, ux34Msg("u1", "user", "aside?"))
	if got := a.ux34Added("side"); len(got) != 1 || got[0].ID != "u1" {
		t.Fatalf("added: %+v", got)
	}
	if a.ux34Added("main") != nil || ux34Of("main") != nil || ux34Of("side") == nil {
		t.Fatal("main thread read as a side chat")
	}
}
