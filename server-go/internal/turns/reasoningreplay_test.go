package turns

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
)

const replayThought = "Let me think step by step about the secret plan."

// chatBody is the Chat Completions body a universally wrapped
// OpenAI-compatible model sends for a history with earlier thinking.
func chatBody(t *testing.T, modelID string) map[string]any {
	t.Helper()
	var body map[string]any
	fetch := func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		return nil, errors.New("captured")
	}
	m := withUniversalMultimodalInput(openaicompat.New(openaicompat.Settings{Name: "opencode-zen", BaseURL: "https://gateway.invalid/v1", APIKey: "k", Fetch: fetch}).ChatModel(modelID))
	prompt := provider.Prompt{
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}},
		{Role: provider.RoleAssistant, Content: []provider.Part{{Type: provider.PartReasoning, Text: replayThought}, {Type: provider.PartText, Text: "Hello!"}}},
		{Role: provider.RoleAssistant, Content: []provider.Part{{Type: provider.PartReasoning, Text: replayThought}}},
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "again"}}},
	}
	_, _ = m.DoGenerate(context.Background(), provider.CallOptions{Prompt: prompt})
	if body == nil {
		t.Fatal("no request sent")
	}
	return body
}

// Discord 琪露诺: Claude on a Chat Completions gateway got earlier turns'
// thinking as reasoning_content and was blocked for distillation.
func TestClaudeOnChatCompletionsGetsNoReasoningReplay(t *testing.T) {
	body := chatBody(t, "claude-opus-5-5")
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), replayThought) {
		t.Fatalf("thinking replayed: %s", raw)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages %s", raw)
	}
	if a := msgs[1].(map[string]any); a["role"] != "assistant" || a["content"] != "Hello!" {
		t.Fatalf("assistant %v", a)
	}
}

func TestReasoningReplayKeptForOtherChatModels(t *testing.T) {
	msgs := chatBody(t, "deepseek-v4.1-flash")["messages"].([]any)
	if got := msgs[1].(map[string]any)["reasoning_content"]; got != replayThought {
		t.Fatalf("reasoning_content %v", got)
	}
}
