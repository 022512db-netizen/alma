package openai

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
)

// chatCaseSettings mirrors the createOpenAI settings a case may carry.
type chatCaseSettings struct {
	APIKey       *string           `json:"apiKey"`
	BaseURL      string            `json:"baseURL"`
	Name         string            `json:"name"`
	Organization string            `json:"organization"`
	Project      string            `json:"project"`
	Headers      map[string]string `json:"headers"`
}

func chatCaseEnv(c golden.Case) func(string) (string, bool) {
	env := map[string]string{}
	c.Field("env", &env)
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestChatGolden(t *testing.T) {
	for _, c := range golden.Load(t, "openai-chat") {
		t.Run(c.Name, func(t *testing.T) {
			var s chatCaseSettings
			c.Field("settings", &s)
			fetch, rec := golden.Serve(t, c)
			p := New(Settings{
				APIKey: s.APIKey, BaseURL: s.BaseURL, Name: s.Name,
				Organization: s.Organization, Project: s.Project, Headers: s.Headers,
				Fetch: fetch, Getenv: chatCaseEnv(c),
			})
			got := golden.RunModel(t, p.Chat(c.String("modelId")), c, rec)
			golden.Compare(t, "openai-chat", c.Name, got)
		})
	}
}
