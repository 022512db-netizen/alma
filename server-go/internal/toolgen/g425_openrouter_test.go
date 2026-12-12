package toolgen

import (
	"context"
	"strings"
	"testing"
)

// G425: an OpenRouter tool model (the activity recorder's suggestions woke
// Node as "tool model: provider type openrouter") is built in Go, as
// getRawAIModel's createOpenRouter; a tool-model call turns an OpenAI
// reasoning model down and leaves the others alone.
func TestG425OpenRouter(t *testing.T) {
	srv, got := upstream(t, func(string, string) (string, string, int) {
		return "application/json", chatOK, 200
	})
	s, db := newService(t)
	add(t, db, "or", "openrouter", "sk-or-test", srv.URL+"/api/v1", nil, "")
	ctx := context.Background()
	text, ok, err := s.Text(ctx, "or", "openai/gpt-5-mini", "S", "q", Usage{MinReasoning: true})
	if err != nil || !ok || text != "  rewritten  " {
		t.Fatalf("Text = %q %v %v", text, ok, err)
	}
	if got.path != "/api/v1/chat/completions" || got.auth != "Bearer sk-or-test" || !strings.Contains(got.ua, "ai-sdk/openrouter/") {
		t.Fatalf("request: %+v", *got)
	}
	if !strings.Contains(got.body, `"reasoning":{"effort":"low","exclude":true}`) || !strings.Contains(got.body, `"model":"openai/gpt-5-mini"`) {
		t.Errorf("body %s", got.body)
	}
	if _, _, err := s.Text(ctx, "or", "anthropic/claude-sonnet-4.5", "S", "q", Usage{MinReasoning: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.body, `"reasoning"`) {
		t.Errorf("a Claude model was given a reasoning effort: %s", got.body)
	}
}
