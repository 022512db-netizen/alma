package turns

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsesAttemptCompletion(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		name     string
		req      TurnAttemptCompletionRequest
		uses, ok bool
	}{
		{"gemini", TurnAttemptCompletionRequest{ModelID: "gemini-2.5-pro", ProviderType: str("google")}, true, true},
		{"upper case", TurnAttemptCompletionRequest{ModelID: "google/GEMINI-3-flash", ProviderType: str("openrouter")}, true, true},
		{"plugin", TurnAttemptCompletionRequest{ModelID: "gemini-x"}, true, true},
		{"image output", TurnAttemptCompletionRequest{ModelID: "gemini-2.5-flash-image", ProviderType: str("google"), ImageOutput: true}, false, true},
		{"acp", TurnAttemptCompletionRequest{ModelID: "gemini-cli", ProviderType: str("acp")}, false, true},
		{"claude", TurnAttemptCompletionRequest{ModelID: "claude-sonnet", ProviderType: str("anthropic")}, false, true},
		{"gemma", TurnAttemptCompletionRequest{ModelID: "gemma-3", ProviderType: str("google")}, false, true},
		{"non-ASCII", TurnAttemptCompletionRequest{ModelID: "GEMİNI", ProviderType: str("google")}, false, false},
	} {
		uses, ok := UsesAttemptCompletion(&c.req)
		if uses != c.uses || ok != c.ok {
			t.Errorf("%s: got %v/%v, want %v/%v", c.name, uses, ok, c.uses, c.ok)
		}
	}
}

func TestServeAttemptCompletion(t *testing.T) {
	for body, want := range map[string]string{
		`{"modelId":"gemini-2.5-pro","providerType":"google","imageOutput":false}`: `{"result":true}`,
		`{"modelId":"gemini-2.5-pro","providerType":null,"imageOutput":true}`:      `{"result":false}`,
		`{"modelId":"gemİni","providerType":null,"imageOutput":false}`:             `{"fallback":"turnattemptcompletion: non-ASCII model id"}`,
	} {
		rec := httptest.NewRecorder()
		ServeAttemptCompletion(rec, httptest.NewRequest("POST", AttemptCompletionPath, strings.NewReader(body)))
		if got := rec.Body.String(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", body, got, want)
		}
	}
}

func TestAttemptCompletionChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_ATTEMPT_COMPLETION", "")
	if env := AttemptCompletionChildEnv([]string{"A=1"}, "http://x"); len(env) != 2 || env[1] != AttemptCompletionEnv+"=http://x" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_ATTEMPT_COMPLETION", "1")
	if env := AttemptCompletionChildEnv([]string{"A=1", AttemptCompletionEnv + "=old"}, "http://x"); len(env) != 1 {
		t.Fatalf("kill switch env %v", env)
	}
}
