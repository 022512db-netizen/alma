package cronops

import (
	"strings"
	"testing"
)

// G260: a conversation holding a credential is written in Go, masked as
// Node's redactSecrets masks it (the expected texts are Node's own output).
func TestG260TranscriptMasksSecrets(t *testing.T) {
	ant := "sk-ant-" + "abcdefghijklmnopqrstu"
	keyed := "token = " + "Zx9" + strings.Repeat("q", 20) + "7Lm"
	bearer := "Authorization: Bearer " + "abcd1234efgh5678"
	row := func(role, text string) any {
		return parse(t, `{"message":{"role":"`+role+`","parts":[{"type":"text","text":`+jsq(text)+`}]}}`)
	}
	got, ok := ConversationTranscript([]any{row("user", "my key is "+ant), row("assistant", keyed), row("user", bearer)})
	want := "## user\n\nmy key is sk-ant-…[redacted 28 chars; write {{alma-secret:59adfb9fc3}} in a tool argument to use the real value]" +
		"\n\n## assistant\n\ntoken = Zx9…[redacted 26 chars; write {{alma-secret:8688505ec2}} in a tool argument to use the real value]" +
		"\n\n## user\n\nAuthorization: Bearer abcd…[redacted 16 chars; write {{alma-secret:3b3914d512}} in a tool argument to use the real value]"
	if !ok || got != want {
		t.Fatalf("got %q %v", got, ok)
	}

	// A fold Go cannot match as Node does, and the kill switch, are Node's.
	if _, ok := ConversationTranscript([]any{row("user", "ſk-ant-"+"abcdefghijklmnopqrstu")}); ok {
		t.Fatal("a long s is Node's")
	}
	t.Setenv("ALMA_NODE_SECRET_REDACT", "1")
	if _, ok := ConversationTranscript([]any{row("user", "my key is "+ant)}); ok {
		t.Fatal("kill switch: a secret is Node's")
	}
	if _, ok := ConversationTranscript([]any{row("user", bearer)}); ok {
		t.Fatal("kill switch: a bearer value is Node's")
	}
	if got, ok := ConversationTranscript([]any{row("user", "plain")}); !ok || got != "## user\n\nplain" {
		t.Fatalf("kill switch, no secret: %q %v", got, ok)
	}
}

func jsq(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
