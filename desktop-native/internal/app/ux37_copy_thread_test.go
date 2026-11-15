package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx37Markdown(t *testing.T) {
	msg := func(role, text string) api.Message {
		var m api.Message
		m.Message.Role = role
		m.Message.Parts = []api.Part{{Type: "text", Text: text}}
		return m
	}
	got := ux37Markdown("Plan", []api.Message{msg("user", "Hi?"), msg("assistant", " Hello \n"), msg("assistant", "  ")})
	want := "# Plan\n\n## You\n\nHi?\n\n## Assistant\n\nHello\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if s := ux37Markdown("", []api.Message{msg("user", "x")}); !strings.HasPrefix(s, "## You") {
		t.Fatalf("untitled: %q", s)
	}
}
