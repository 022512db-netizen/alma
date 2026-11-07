package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestPalMatch(t *testing.T) {
	cases := []struct {
		value    string
		keywords []string
		search   string
		want     bool
	}{
		{"action:new-chat", []string{"new", "chat"}, "", true},
		{"action:new-chat", []string{"new", "chat"}, "NEW ch", true},
		{"action:new-chat", []string{"new", "chat"}, "new gallery", false},
		{"thread:abc", nil, "anything", true},
		{"file:x", nil, "anything", true},
		{"recent:Say hi", nil, "say", true},
	}
	for _, c := range cases {
		if got := palMatch(c.value, c.keywords, c.search); got != c.want {
			t.Errorf("palMatch(%q, %v, %q) = %v", c.value, c.keywords, c.search, got)
		}
	}
}

func TestNestedUpdate(t *testing.T) {
	tree := map[string]any{"chat": map[string]any{"a": 1.0, "soundEffects": map[string]any{"enabled": false, "volume": 0.5}}}
	got := nestedUpdate(tree, []string{"chat", "soundEffects", "enabled"}, true)
	want := map[string]any{"chat": map[string]any{"a": 1.0, "soundEffects": map[string]any{"enabled": true, "volume": 0.5}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("nestedUpdate = %v, want %v", got, want)
	}
}

func TestSettingDefaults(t *testing.T) {
	a := &App{settingsTree: map[string]any{"chat": map[string]any{"streamResponse": false}}}
	if v := a.settingAt("general.theme"); v != "system" {
		t.Errorf("unset theme = %v, want the renderer's default", v)
	}
	if v := a.settingAt("chat.streamResponse"); v != false {
		t.Errorf("stored false read as %v", v)
	}
}

func TestBuildSnippet(t *testing.T) {
	msg := func(s string) api.Message {
		var m api.Message
		m.Message.Parts = append(m.Message.Parts, api.Part{Type: "text", Text: s})
		return m
	}
	long := "0123456789012345678901234567890123456789012345678901234567890123456789 needle 0123456789012345678901234567890123456789012345678901234567890123456789"
	r := &api.ThreadSearchResult{Messages: []api.Message{msg("nothing here"), msg(long)}}
	got := []rune(buildSnippet(r, "NEEDLE"))
	if got[0] != '…' || got[len(got)-1] != '…' || len(got) != 2+40+6+40 {
		t.Errorf("snippet %q", string(got))
	}
	r = &api.ThreadSearchResult{Messages: []api.Message{msg("first message")}}
	if s := buildSnippet(r, "zzz"); s != "first message" {
		t.Errorf("fallback snippet %q", s)
	}
}
