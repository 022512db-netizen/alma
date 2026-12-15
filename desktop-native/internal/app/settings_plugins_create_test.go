package app

import (
	"strings"
	"testing"
)

func TestSettingsPluginsCreateWithAI(t *testing.T) {
	a := New()
	a.current = "t1"
	a.draft["t1"] = "existing"
	a.settingsOpen = true

	a.plCreateWithAI()

	if a.settingsOpen {
		t.Fatal("settingsOpen should be false after plCreateWithAI")
	}
	if a.current != "" {
		t.Fatalf("current = %q, want empty (new chat)", a.current)
	}
	got := a.draft[""]
	if !strings.Contains(got, "plugin-creator") {
		t.Fatalf("new chat draft = %q, want mention of plugin-creator skill", got)
	}
	if a.draft["t1"] != "existing" {
		t.Fatal("existing thread draft should remain intact")
	}
	if a.cmp.refFocus == nil || *a.cmp.refFocus != "" || a.cmp.caret != len([]rune(got)) {
		t.Fatalf("expected composer focus on new chat with caret at %d, got focus=%v caret=%d", len([]rune(got)), a.cmp.refFocus, a.cmp.caret)
	}
	if a.generating[""] || a.cmp.submitting {
		t.Fatal("plCreateWithAI should stage prompt for user review rather than auto-sending")
	}
}
