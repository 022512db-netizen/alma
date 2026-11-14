package anthropic

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
)

// caseSettings mirrors the createAnthropic settings a case may carry.
type caseSettings struct {
	APIKey    *string           `json:"apiKey"`
	AuthToken string            `json:"authToken"`
	BaseURL   *string           `json:"baseURL"`
	Name      string            `json:"name"`
	Headers   map[string]string `json:"headers"`
}

func caseEnv(c golden.Case) func(string) (string, bool) {
	env := map[string]string{}
	c.Field("env", &env)
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestAnthropicGolden(t *testing.T) {
	for _, c := range golden.Load(t, "anthropic") {
		t.Run(c.Name, func(t *testing.T) {
			var s caseSettings
			c.Field("settings", &s)
			fetch, rec := golden.Serve(t, c)
			p, err := New(Settings{
				APIKey: s.APIKey, AuthToken: s.AuthToken, BaseURL: s.BaseURL, Name: s.Name,
				Headers: s.Headers, Fetch: fetch, Getenv: caseEnv(c),
			})
			if err != nil {
				golden.Compare(t, "anthropic", c.Name, map[string]any{"error": golden.ErrorJSON(err), "requests": []golden.Request{}})
				return
			}
			got := golden.RunModel(t, p.LanguageModel(c.String("modelId")), c, rec)
			golden.Compare(t, "anthropic", c.Name, got)
		})
	}
}
