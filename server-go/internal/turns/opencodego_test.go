package turns

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestOpenCodeGoFormat(t *testing.T) {
	for _, c := range []struct{ model, avail, want string }{
		{"kimi-k2", "", "openai-chat"},
		{"qwen3-coder", "", "anthropic"},
		{"grok-4", "", "openai-responses"},
		{"gemini-3", "", "google"},
		{"gpt-5", `[{"id":"gpt-5","apiFormat":"openai-chat"}]`, "openai-responses"},
		{"kimi-k2", `[{"id":"kimi-k2","apiFormat":"anthropic"}]`, "anthropic"},
		{"kimi-k2", `[{"id":"kimi-k2","apiFormat":"bogus"}]`, "openai-chat"},
		{"qwen3", `[{"id":"qwen3","apiFormat":"openai-chat"}]`, "openai-chat"},
		{"claude-4", `[{"id":"claude-4","apiFormat":"openai-chat"}]`, "anthropic"},
		{"grok-4", `not json`, "openai-responses"},
	} {
		if got := openCodeGoFormat(c.model, c.avail); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.model, c.avail, got, c.want)
		}
	}
	if got := openCodeGoBase(" https://opencode.ai/inference/v1// "); got != openCodeGoBaseURL {
		t.Fatalf("legacy base: %s", got)
	}
	if got := openCodeGoBase("https://gw.test/x/"); got != "https://gw.test/x" {
		t.Fatalf("custom base: %s", got)
	}
	if !regexp.MustCompile(`^alma-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(openCodeGoSessionID("  ")) {
		t.Fatal("fresh session id")
	}
}

func TestGoogleThinkingLevelFallback(t *testing.T) {
	var bodies []string
	reply := func(status int, text string) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(text)), Header: http.Header{}}
	}
	fetch := googleThinkingLevelFallback(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if len(bodies) == 1 {
			return reply(400, `{"error":{"message":"Thinking budget is not supported for this model."}}`), nil
		}
		return reply(200, "ok"), nil
	})
	req := func(body string) *http.Request {
		r, _ := http.NewRequest("POST", "https://g.test/x", bytes.NewReader([]byte(body)))
		return r
	}
	res, err := fetch(req(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":8000,"includeThoughts":true}}}`))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("retry: %v %v", res, err)
	}
	if len(bodies) != 2 || bodies[1] != `{"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingLevel":"medium"}}}` {
		t.Fatalf("bodies: %q", bodies)
	}

	// The retry keeps JSON.stringify's key order: thinkingLevel goes last in
	// thinkingConfig ({...rest, thinkingLevel}), every other key stays put.
	bodies = nil
	res, err = fetch(req(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":20000,"includeThoughts":true},"maxOutputTokens":1.5e3},"contents":[]}`))
	if err != nil || res.StatusCode != 200 || len(bodies) != 2 ||
		bodies[1] != `{"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingLevel":"high"},"maxOutputTokens":1500},"contents":[]}` {
		t.Fatalf("order: %v %q", err, bodies)
	}

	// Another 400 is passed through with its body intact.
	bodies = nil
	fetch = googleThinkingLevelFallback(func(r *http.Request) (*http.Response, error) {
		bodies = append(bodies, "x")
		return reply(400, "bad thinkingBudget value"), nil
	})
	res, _ = fetch(req(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":1}}}`))
	b, _ := io.ReadAll(res.Body)
	if len(bodies) != 1 || res.StatusCode != 400 || string(b) != "bad thinkingBudget value" {
		t.Fatalf("passthrough: %d %q %d", res.StatusCode, b, len(bodies))
	}
	for budget, want := range map[float64]string{4096: "low", 4097: "medium", 16384: "medium", 20000: "high"} {
		if got := thinkingLevelForBudget(budget); got != want {
			t.Errorf("%v: %s", budget, got)
		}
	}
}
