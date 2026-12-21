package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

// Discord: zhdovelie: Gemini behind an Anthropic relay answered 400
// "missing a thought_signature" to every request that ended in tool results.
func TestRelayedGeminiUserTurn(t *testing.T) {
	msgs := []ai.ModelMessage{
		{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "go"}}},
		{Role: "assistant", Parts: []ai.ModelPart{{Type: "tool-call", ToolName: "Bash"}}},
		{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolName: "Bash"}}},
	}
	out, changed := relayedGeminiUserTurn(msgs)
	if !changed || len(out) != 4 || out[3].Role != "user" || out[3].Parts[0].Text != relayedGeminiContinue {
		t.Fatalf("tool tail: %v %+v", changed, out)
	}
	if len(msgs) != 3 {
		t.Error("input changed")
	}
	if _, changed := relayedGeminiUserTurn(out); changed {
		t.Error("user tail changed")
	}
	if _, changed := relayedGeminiUserTurn(nil); changed {
		t.Error("empty changed")
	}
}
