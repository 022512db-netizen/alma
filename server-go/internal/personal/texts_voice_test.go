package personal

import (
	"strings"
	"testing"
)

// Companion persona off: the main conversation keeps its role but not the
// texting voice (Discord: flydreamu2).
func TestWithoutPersonalVoice(t *testing.T) {
	full := MainThreadContextText(nil, true)
	plain := WithoutPersonalVoice(full)
	if strings.Contains(plain, "[How to talk here]") {
		t.Fatal("voice kept")
	}
	if !strings.HasPrefix(plain, "[Main conversation]") {
		t.Fatalf("main role lost: %.60q", plain)
	}
	if WithoutPersonalVoice(BackgroundRulesText(Settings{})) != BackgroundRulesText(Settings{}) {
		t.Fatal("background rules changed")
	}
}
