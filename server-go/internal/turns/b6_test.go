package turns

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

var errB6Stop = errors.New("stop")

// TestTypedModelRequests: each B6 provider type sends to the URL, with the
// auth header, that server.ts getAIModel's construction does.
func TestTypedModelRequests(t *testing.T) {
	key := "sk"
	f := false
	cases := []struct {
		name     string
		pr       typedProvider
		model    string
		parallel *bool
		url      string
		header   [2]string
		body     string // substring of the body
	}{
		{name: "google default", pr: typedProvider{Type: "google", APIKey: &key}, model: "gemini-2.5-pro",
			url: "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", header: [2]string{"x-goog-api-key", "sk"}},
		{name: "google base", pr: typedProvider{Type: "google", APIKey: &key, BaseURL: "http://g/v1beta/"}, model: "gemini-x",
			url: "http://g/v1beta/models/gemini-x:streamGenerateContent?alt=sse", header: [2]string{"x-goog-api-key", "sk"}},
		{name: "moonshot", pr: typedProvider{Type: "moonshot", APIKey: &key}, model: "kimi-k2",
			url: "https://api.moonshot.cn/v1/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "volcengine", pr: typedProvider{Type: "volcengine", APIKey: &key}, model: "doubao",
			url: "https://ark.cn-beijing.volces.com/api/v3/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "zai", pr: typedProvider{Type: "zai-coding-plan", APIKey: &key}, model: "glm-4.6",
			url: "https://api.z.ai/api/coding/paas/v4/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "ollama no key", pr: typedProvider{Type: "ollama"}, model: "llama3",
			url: "http://localhost:11434/v1/chat/completions", header: [2]string{"authorization", "Bearer ollama"}},
		{name: "ollama base", pr: typedProvider{Type: "ollama", BaseURL: "http://o:1/v1"}, model: "llama3",
			url: "http://o:1/v1/chat/completions", header: [2]string{"authorization", "Bearer ollama"}},
		{name: "kimi", pr: typedProvider{Type: "kimi-coding-plan", APIKey: &key}, model: "kimi-for-coding",
			url: "https://api.kimi.com/coding/v1/messages", header: [2]string{"anthropic-beta", anthropicBetaHeader}},
		{name: "deepseek", pr: typedProvider{Type: "deepseek", APIKey: &key}, model: "deepseek-chat",
			url: "https://api.deepseek.com/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "deepseek responses", pr: typedProvider{Type: "deepseek", APIKey: &key}, model: "DeepSeek-V4-Pro ",
			url: "https://api.deepseek.com/responses", header: [2]string{"authorization", "Bearer sk"}, body: `"store":false`},
		{name: "deepseek responses base", pr: typedProvider{Type: "deepseek", APIKey: &key, BaseURL: "http://d/v1"}, model: "deepseek-v4-flash",
			url: "http://d/v1/responses", header: [2]string{"authorization", "Bearer sk"}, body: `"store":false`},
		{name: "openrouter parallel off", pr: typedProvider{Type: "openrouter", APIKey: &key}, model: "anthropic/claude", parallel: &f,
			url: "https://openrouter.ai/api/v1/chat/completions", header: [2]string{"authorization", "Bearer sk"}, body: `"parallel_tool_calls":false`},
		{name: "azure chat", pr: typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://myres.openai.azure.com"}, model: "gpt-4o",
			url: "https://myres.openai.azure.com/openai/deployments/gpt-4o/chat/completions?api-version=2024-08-01-preview", header: [2]string{"api-key", "sk"}},
		{name: "azure chat version", pr: typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://myres.openai.azure.com/", APIVersion: "2025-01-01"}, model: "gpt-4o",
			url: "https://myres.openai.azure.com/openai/deployments/gpt-4o/chat/completions?api-version=2025-01-01", header: [2]string{"api-key", "sk"}},
		{name: "azure responses", pr: typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://myres.openai.azure.com", IsResponseAPI: true, APIVersion: "ignored"}, model: "gpt-5",
			url: "https://myres.openai.azure.com/openai/v1/responses?api-version=v1", header: [2]string{"api-key", "sk"}},
		{name: "cf anthropic", pr: typedProvider{Type: "cloudflare-ai-gateway", APIKey: &key, BaseURL: "https://gateway.ai.cloudflare.com/v1/a/g/Anthropic"}, model: "claude",
			url: "https://gateway.ai.cloudflare.com/v1/a/g/Anthropic/messages", header: [2]string{"anthropic-beta", anthropicBetaHeader}},
		{name: "cf google", pr: typedProvider{Type: "cloudflare-ai-gateway", APIKey: &key, BaseURL: "https://gateway.ai.cloudflare.com/v1/a/g/google-ai-studio/v1beta"}, model: "gemini",
			url: "https://gateway.ai.cloudflare.com/v1/a/g/google-ai-studio/v1beta/models/gemini:streamGenerateContent?alt=sse", header: [2]string{"x-goog-api-key", "sk"}},
		{name: "cf openai", pr: typedProvider{Type: "cloudflare-ai-gateway", APIKey: &key, BaseURL: "https://gateway.ai.cloudflare.com/v1/a/g/openai"}, model: "gpt-4o",
			url: "https://gateway.ai.cloudflare.com/v1/a/g/openai/responses", header: [2]string{"authorization", "Bearer sk"}},
		{name: "opencode-go chat", pr: typedProvider{Type: "opencode-go", APIKey: &key, SessionID: "t1"}, model: "kimi-k2",
			url: "https://opencode.ai/inference/go/v1/chat/completions", header: [2]string{"x-opencode-session", "t1"}},
		{name: "opencode-go legacy base", pr: typedProvider{Type: "opencode-go", APIKey: &key, BaseURL: "https://opencode.ai/zen/go/v1/", SessionID: "t1"}, model: "kimi-k2",
			url: "https://opencode.ai/inference/go/v1/chat/completions", header: [2]string{"user-agent", "Alma-Desktop/1.0"}},
		{name: "opencode-go claude stored chat", pr: typedProvider{Type: "opencode-go", APIKey: &key, AvailableModels: `[{"id":"claude-x","apiFormat":"openai-chat"}]`}, model: "claude-x",
			url: "https://opencode.ai/inference/go/v1/messages", header: [2]string{"x-api-key", "sk"}},
		{name: "opencode-go qwen stored chat", pr: typedProvider{Type: "opencode-go", APIKey: &key, AvailableModels: `[{"id":"qwen3","apiFormat":"openai-chat"}]`}, model: "qwen3",
			url: "https://opencode.ai/inference/go/v1/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "opencode-go minimax", pr: typedProvider{Type: "opencode-go", APIKey: &key, BaseURL: "https://gw.test/v1"}, model: "MiniMax-M2",
			url: "https://gw.test/v1/messages", header: [2]string{"x-api-key", "sk"}},
		{name: "opencode-go gpt", pr: typedProvider{Type: "opencode-go", APIKey: &key}, model: "gpt-5",
			url: "https://opencode.ai/inference/go/v1/responses", header: [2]string{"authorization", "Bearer sk"}},
		{name: "opencode-go gemini", pr: typedProvider{Type: "opencode-go", APIKey: &key}, model: "gemini-3-pro",
			url: "https://opencode.ai/inference/go/v1/models/gemini-3-pro:streamGenerateContent?alt=sse", header: [2]string{"x-goog-api-key", "sk"}},
		{name: "aihubmix chat", pr: typedProvider{Type: "aihubmix", APIKey: &key}, model: "deepseek-v3",
			url: "https://api.inferera.com/v1/chat/completions", header: [2]string{"app-code", "OJQA1051"}, body: `"include_usage":true`},
		{name: "aihubmix legacy base", pr: typedProvider{Type: "aihubmix", APIKey: &key, BaseURL: "https://aihubmix.com/v1/"}, model: "deepseek-v3",
			url: "https://api.inferera.com/v1/chat/completions", header: [2]string{"authorization", "Bearer sk"}},
		{name: "aihubmix claude 3.7", pr: typedProvider{Type: "aihubmix", APIKey: &key, BaseURL: "https://gw.test/v1"}, model: "claude-3-7-sonnet",
			url: "https://gw.test/v1/chat/completions", header: [2]string{"anthropic-beta", "output-128k-2025-02-19"}},
		{name: "aihubmix claude 3.7 raw", pr: typedProvider{Type: "aihubmix", APIKey: &key, BaseURL: "https://gw.test/v1", AihubmixNoOutput128K: true}, model: "claude-3-7-sonnet",
			url: "https://gw.test/v1/chat/completions", header: [2]string{"anthropic-beta", ""}},
		{name: "aihubmix catalog responses", pr: typedProvider{Type: "aihubmix", APIKey: &key, AihubmixResponses: true}, model: "gpt-5",
			url: "https://api.inferera.com/v1/responses", header: [2]string{"app-code", "OJQA1051"}},
		{name: "aihubmix provider responses", pr: typedProvider{Type: "aihubmix", APIKey: &key, IsResponseAPI: true}, model: "o3",
			url: "https://api.inferera.com/v1/responses", header: [2]string{"authorization", "Bearer sk"}},
	}
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotURL, gotBody string
			var gotHeader http.Header
			fetch := func(r *http.Request) (*http.Response, error) {
				gotURL = r.URL.String()
				gotHeader = r.Header.Clone()
				if r.Body != nil {
					b, _ := io.ReadAll(r.Body)
					gotBody = string(b)
				}
				return nil, errB6Stop
			}
			m, err := typedModel(c.pr, c.model, fetch, c.parallel)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
			if gotURL != c.url {
				t.Fatalf("url = %s, want %s", gotURL, c.url)
			}
			if v := gotHeader.Get(c.header[0]); v != c.header[1] {
				t.Fatalf("%s = %q, want %q", c.header[0], v, c.header[1])
			}
			if c.body != "" && !strings.Contains(gotBody, c.body) {
				t.Fatalf("body %s lacks %s", gotBody, c.body)
			}
		})
	}
}

func TestTypedModelRefusals(t *testing.T) {
	if _, err := typedModel(typedProvider{Type: "azure"}, "m", nil, nil); err == nil || !strings.Contains(err.Error(), "Base URL (Azure resource endpoint) is required") {
		t.Fatalf("azure without a base URL: %v", err)
	}
	for _, typ := range []string{"copilot", "claude-subscription", "acp"} {
		if _, err := typedModel(typedProvider{Type: typ}, "m", nil, nil); err == nil {
			t.Fatalf("%s must stay in Node", typ)
		}
	}
	if got := azureResourceName("https://My-Res.openai.azure.com/openai/deployments"); got != "My-Res" {
		t.Fatalf("resource name = %q", got)
	}
}

// TestTypedModelAzureTestHost: ALMA_TEST_AZURE_HTTP=1 (contract suite only)
// sends the URLs createAzure builds for the resource ct-mock-<port> to
// http://127.0.0.1:<port>, path and query unchanged, as getAIModel does.
func TestTypedModelAzureTestHost(t *testing.T) {
	key := "sk"
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	urlOf := func(pr typedProvider) string {
		var got string
		fetch := func(r *http.Request) (*http.Response, error) {
			got = r.URL.String() + " host=" + r.Host
			return nil, errB6Stop
		}
		m, err := typedModel(pr, "dep", fetch, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
		return got
	}
	chat := typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://ct-mock-9.openai.azure.com"}
	resp := typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://ct-mock-9.openai.azure.com", IsResponseAPI: true}
	other := typedProvider{Type: "azure", APIKey: &key, BaseURL: "https://myres.openai.azure.com"}
	t.Setenv("ALMA_TEST_AZURE_HTTP", "")
	if got := urlOf(chat); got != "https://ct-mock-9.openai.azure.com/openai/deployments/dep/chat/completions?api-version=2024-08-01-preview host=ct-mock-9.openai.azure.com" {
		t.Fatalf("without the hook: %s", got)
	}
	t.Setenv("ALMA_TEST_AZURE_HTTP", "1")
	if got := urlOf(chat); got != "http://127.0.0.1:9/openai/deployments/dep/chat/completions?api-version=2024-08-01-preview host=127.0.0.1:9" {
		t.Fatalf("chat: %s", got)
	}
	if got := urlOf(resp); got != "http://127.0.0.1:9/openai/v1/responses?api-version=v1 host=127.0.0.1:9" {
		t.Fatalf("responses: %s", got)
	}
	if got := urlOf(other); got != "https://myres.openai.azure.com/openai/deployments/dep/chat/completions?api-version=2024-08-01-preview host=myres.openai.azure.com" {
		t.Fatalf("another resource: %s", got)
	}
}

func step(finish string, text string, calls ...string) *ai.StepResult {
	s := &ai.StepResult{FinishReason: finish}
	if text != "" {
		s.Content = append(s.Content, ai.StreamPart{Type: "text", Text: text})
	}
	for _, c := range calls {
		s.Content = append(s.Content, ai.StreamPart{Type: "tool-call", ToolName: c})
	}
	return s
}

// TestCompletionRecovery ports completionRecovery.test.ts's budgets plus
// streamTurn's session flag and final-answer check.
func TestCompletionRecovery(t *testing.T) {
	c := newCompletionRecovery(false)
	if other, done := c.observe([]*ai.StepResult{step("tool-calls", "", "AttemptCompletion")}); other || !done {
		t.Fatalf("AttemptCompletion only: other=%v done=%v", other, done)
	}
	if other, _ := c.observe([]*ai.StepResult{step("tool-calls", "", "Bash")}); !other {
		t.Fatal("Bash must set calledOther")
	}
	// The session flag sticks.
	if other, _ := c.observe(nil); !other {
		t.Fatal("calledOther must persist")
	}
	for i := 0; i < 3; i++ {
		if !c.takeStepReminder() {
			t.Fatalf("reminder %d refused", i)
		}
	}
	if c.takeStepReminder() {
		t.Fatal("a 4th reminder must be refused")
	}
	// Reminders do not spend the retry budget.
	for i := 1; i <= 3; i++ {
		if !c.shouldRetry(false, "stop", true, false, false) {
			t.Fatalf("retry %d refused", i)
		}
		if n := c.startRetry(); n != i {
			t.Fatalf("startRetry = %d", n)
		}
	}
	if c.shouldRetry(false, "stop", true, false, false) {
		t.Fatal("a 4th retry must be refused")
	}
	d := newCompletionRecovery(true)
	for _, tc := range []struct {
		aborted            bool
		finish             string
		other, done, final bool
		want               bool
	}{
		{false, "stop", true, false, false, true},
		{true, "stop", true, false, false, false},
		{false, "error", true, false, false, false},
		{false, "content-filter", true, false, false, false},
		{false, "stop", false, false, false, false},
		{false, "stop", true, true, false, false},
		{false, "stop", true, false, true, false},
	} {
		if got := d.shouldRetry(tc.aborted, tc.finish, tc.other, tc.done, tc.final); got != tc.want {
			t.Fatalf("%+v: got %v", tc, got)
		}
	}
	if !hasFinalAnswer(step("stop", " done ")) || hasFinalAnswer(step("stop", "  ")) || hasFinalAnswer(step("tool-calls", "x")) || hasFinalAnswer(step("stop", "x", "Bash")) {
		t.Fatal("hasFinalAnswer")
	}
	if got := len(stopConditions(nil, true, nil)); got != 3 {
		t.Fatalf("gemini stopWhen has %d conditions", got)
	}
}
