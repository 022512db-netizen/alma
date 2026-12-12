package toolgen

import (
	"context"
	"strings"
	"testing"
)

// G426: Google and DeepSeek tool models are built in Go, as getRawAIModel's.
func TestG426GoogleDeepSeek(t *testing.T) {
	srv, got := upstream(t, func(path, _ string) (string, string, int) {
		if strings.Contains(path, ":generateContent") {
			return "application/json", `{"candidates":[{"content":{"role":"model","parts":[{"text":"gem"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1,"totalTokenCount":4}}`, 200
		}
		return "application/json", chatOK, 200
	})
	s, db := newService(t)
	add(t, db, "g", "google", "gk-test", srv.URL+"/v1beta", nil, `available_models = '[{"id":"gemini-3-flash","capabilities":{"reasoning":true}}]'`)
	add(t, db, "ds", "deepseek", "dk-test", srv.URL+"/v1", nil, `available_models = '[{"id":"deepseek-reasoner","capabilities":{"reasoning":true}}]'`)
	ctx := context.Background()
	text, ok, err := s.Text(ctx, "g", "gemini-3-flash", "S", "q", Usage{MinReasoning: true})
	if err != nil || !ok || text != "gem" {
		t.Fatalf("google: %q %v %v", text, ok, err)
	}
	if got.path != "/v1beta/models/gemini-3-flash:generateContent" || !strings.Contains(got.body, `"thinkingLevel":"low"`) {
		t.Fatalf("google request %s %s", got.path, got.body)
	}
	text, ok, err = s.Text(ctx, "ds", "deepseek-reasoner", "S", "q", Usage{MinReasoning: true})
	if err != nil || !ok || text != "  rewritten  " {
		t.Fatalf("deepseek: %q %v %v", text, ok, err)
	}
	if got.path != "/v1/chat/completions" || got.auth != "Bearer dk-test" || !strings.Contains(got.body, `"thinking":{"type":"disabled"}`) {
		t.Fatalf("deepseek request %s %s %s", got.path, got.auth, got.body)
	}
}
