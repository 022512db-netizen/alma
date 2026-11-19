package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func n1PromoteMsg(t *testing.T, raw string) *api.Message {
	t.Helper()
	var m api.Message
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

// Claude's thinking summarizes private reasoning; it is never the answer
// (Discord: 琪露诺 — "I'm …" thinking showed as the reply body).
func TestN1PromoteSkipsClaudeThinkingAndCutOffTurns(t *testing.T) {
	plain := `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"step-start"},{"type":"reasoning","text":"answer"}]},"metadata":{}}`
	if got := n1PromoteIndex(n1PromoteMsg(t, plain), false); got != 1 {
		t.Fatalf("plain trailing reasoning: got %d, want 1", got)
	}
	for name, raw := range map[string]string{
		"signed":   `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"I'm checking","providerMetadata":{"anthropic":{"signature":"sig"}}}]},"metadata":{}}`,
		"redacted": `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"x","providerMetadata":{"anthropic":{"redactedData":"enc"}}}]},"metadata":{}}`,
		"refusal":  `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"I'm looking"}]},"metadata":{"turnEndReason":"refusal"}}`,
		"error":    `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"I'm looking"}]},"metadata":{"turnEndReason":"error"}}`,
	} {
		if got := n1PromoteIndex(n1PromoteMsg(t, raw), false); got != -1 {
			t.Errorf("%s: got %d, want -1", name, got)
		}
	}
	gemini := `{"id":"a","message":{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"answer","providerMetadata":{"google":{"thoughtSignature":"s"}}}]},"metadata":{"turnEndReason":"STOP"}}`
	if got := n1PromoteIndex(n1PromoteMsg(t, gemini), false); got != 0 {
		t.Fatalf("gemini thought: got %d, want 0", got)
	}
}
