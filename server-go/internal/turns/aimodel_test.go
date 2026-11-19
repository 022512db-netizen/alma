package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestAIModelChildEnv(t *testing.T) {
	if env := AIModelChildEnv([]string{AIModelEnv + "=0"}); len(env) != 1 || env[0] != AIModelEnv+"=1" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_AI_MODEL", "1")
	if env := AIModelChildEnv(nil); len(env) != 0 {
		t.Fatalf("kill switch env %v", env)
	}
}

// The provider ids the Node SDKs give getAIModel's models, and whether
// sendsNativeToolResultImages counts them native: Go's models must agree.
func TestTypedModelProviderIDs(t *testing.T) {
	key := "k"
	for _, c := range []struct {
		pr     typedProvider
		model  string
		want   string
		native bool
	}{
		{typedProvider{Type: "google"}, "gemini-x", "google.generative-ai", true},
		{typedProvider{Type: "deepseek"}, "deepseek-chat", "deepseek.chat", false},
		{typedProvider{Type: "deepseek"}, "deepseek-v4-pro", "openai.responses", true},
		{typedProvider{Type: "openrouter"}, "a/b", "openrouter", false},
		{typedProvider{Type: "azure", BaseURL: "https://r.openai.azure.com"}, "d", "azure.chat", false},
		{typedProvider{Type: "azure", BaseURL: "https://r.openai.azure.com", IsResponseAPI: true}, "d", "azure.responses", true},
		{typedProvider{Type: "moonshot"}, "kimi-k2", "moonshot.chat", false},
		{typedProvider{Type: "volcengine"}, "v", "volcengine.chat", false},
		{typedProvider{Type: "zai-coding-plan"}, "glm", "zai-coding-plan.chat", false},
		{typedProvider{Type: "ollama"}, "llama", "ollama.chat", false},
		{typedProvider{Type: "kimi-coding-plan"}, "k", "anthropic.messages", true},
		{typedProvider{Type: "cloudflare-ai-gateway", BaseURL: "https://g/x/anthropic"}, "c", "anthropic.messages", true},
		{typedProvider{Type: "cloudflare-ai-gateway", BaseURL: "https://g/x/google-ai-studio"}, "g", "google.generative-ai", true},
		{typedProvider{Type: "cloudflare-ai-gateway", BaseURL: "https://g/x/openai"}, "o", "openai.responses", true},
		{typedProvider{Type: "aihubmix"}, "m", "aihubmix.chat", false},
		{typedProvider{Type: "aihubmix", AihubmixResponses: true}, "m", "aihubmix.responses", true},
	} {
		c.pr.APIKey = &key
		m, err := typedModel(c.pr, c.model, nil, nil)
		if err != nil {
			t.Fatalf("%s %s: %v", c.pr.Type, c.model, err)
		}
		if got := m.Provider(); got != c.want || sendsNativeToolResultImages(got) != c.native {
			t.Errorf("%s %s: provider %q native %t, want %q %t", c.pr.Type, c.model, got, sendsNativeToolResultImages(got), c.want, c.native)
		}
	}
	for id, native := range map[string]bool{
		"openai.responses": true, "anthropic.messages": true, "google.generative-ai": true, "vertex.anthropic": true,
		"amazon-bedrock": true, "openai.chat": false, "my-proxy.chat": false, "anthropic-proxy.chat": true, "": false,
	} {
		if sendsNativeToolResultImages(id) != native {
			t.Errorf("%q: native %t", id, !native)
		}
	}
}

func TestGetAIModelLogLines(t *testing.T) {
	yes := true
	for _, c := range []struct {
		p    nodebridge.TurnPrepareResponse
		want string
	}{
		{nodebridge.TurnPrepareResponse{ModelID: "GPT-5.1", Provider: &nodebridge.TurnProvider{Type: "openai"}}, "[openai] Using Responses API for model: GPT-5.1"},
		{nodebridge.TurnPrepareResponse{ModelID: "gpt-4o", Provider: &nodebridge.TurnProvider{Type: "openai"}}, ""},
		{nodebridge.TurnPrepareResponse{ModelID: "m", Provider: &nodebridge.TurnProvider{Type: "aihubmix", IsResponseAPI: &yes}}, "[aihubmix] Using Responses API for model: m"},
		{nodebridge.TurnPrepareResponse{ModelID: "m", Provider: &nodebridge.TurnProvider{Type: "aihubmix"}}, ""},
		{nodebridge.TurnPrepareResponse{ModelID: "k2", Provider: &nodebridge.TurnProvider{Type: "moonshot"}}, "[Moonshot] Using baseURL: https://api.moonshot.cn/v1, model: k2"},
		{nodebridge.TurnPrepareResponse{ModelID: "g", Provider: &nodebridge.TurnProvider{Type: "zai-coding-plan", BaseURL: "http://z"}}, "[Z.AI Coding Plan] Using baseURL: http://z, model: g"},
		{nodebridge.TurnPrepareResponse{ModelID: "k", Provider: &nodebridge.TurnProvider{Type: "kimi-coding-plan"}}, "[Kimi Coding Plan] Using baseURL: https://api.kimi.com/coding/v1, model: k"},
		{nodebridge.TurnPrepareResponse{ModelID: "x", Provider: &nodebridge.TurnProvider{Type: "anthropic"}}, ""},
	} {
		got := getAIModelLogLines(&c.p)
		if (c.want == "" && len(got) != 0) || (c.want != "" && (len(got) != 1 || got[0] != c.want)) {
			t.Errorf("%s %s: %q, want %q", c.p.Provider.Type, c.p.ModelID, got, c.want)
		}
	}
}
