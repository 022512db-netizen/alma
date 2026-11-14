package deepseek

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
)

type caseSettings struct {
	BaseURL string            `json:"baseURL"`
	APIKey  *string           `json:"apiKey"`
	Headers map[string]string `json:"headers"`
}

func TestDeepSeekGolden(t *testing.T) {
	for _, c := range golden.Load(t, "deepseek") {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			var cs caseSettings
			c.Field("settings", &cs)
			p := New(Settings{
				APIKey: cs.APIKey, BaseURL: cs.BaseURL, Headers: cs.Headers, Fetch: fetch,
				Getenv:     func(string) (string, bool) { return "", false },
				GenerateID: func() string { return "generated-id" },
			})
			golden.Compare(t, "deepseek", c.Name, golden.RunModel(t, p.Chat(c.String("modelId")), c, rec))
		})
	}
}
