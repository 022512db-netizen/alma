package herdr

import (
	"strings"
	"testing"
)

// agy prints a refused turn only on its screen; the chat reads it there.
func failureScreen(body ...string) string {
	rule := strings.Repeat("─", 60)
	lines := append([]string{"      ▄▀▀▄        Antigravity CLI 1.5.10", "     ▀▀▀▀▀▀       Gemini 3.8 Flash (High)", rule}, body...)
	lines = append(lines, rule, ">", rule, "? for shortcuts                       auto · Gemini 3.8 Flash · high")
	return strings.Join(lines, "\n")
}

func TestScreenFailureAfterTheMessageSent(t *testing.T) {
	f := ParseScreenFailure(failureScreen(
		"> 测试一下",
		"⚠ This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.",
		"Error ID: 19fb867c-c336-456b-b6cd-69ba8552f134-1",
	))
	if f == nil {
		t.Fatal("no failure")
	}
	if f.Message != "This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product." {
		t.Errorf("message %q", f.Message)
	}
	if f.ErrorID != "19fb867c-c336-456b-b6cd-69ba8552f134-1" {
		t.Errorf("error ID %q", f.ErrorID)
	}
}

func TestScreenFailureWrapped(t *testing.T) {
	f := ParseScreenFailure(failureScreen(
		"> a long message that wraps",
		"  onto a second row",
		"",
		"⚠ This service has been disabled in this",
		"account for violation of Terms of Service.",
		"Error ID: abc-1",
	))
	if f == nil || f.Message != "This service has been disabled in this account for violation of Terms of Service." {
		t.Fatalf("got %+v", f)
	}
}

func TestScreenFailureNotAReply(t *testing.T) {
	if f := ParseScreenFailure(failureScreen("> 测试一下", "", "Hello! How can I help?")); f != nil {
		t.Errorf("a reply read as %+v", f)
	}
	if f := ParseScreenFailure(failureScreen("> hi", "⚠ quota low", "", "Here you go.")); f != nil {
		t.Errorf("the agent went on after it: %+v", f)
	}
	if f := ParseScreenFailure(failureScreen()); f != nil {
		t.Errorf("nothing sent yet: %+v", f)
	}
}
