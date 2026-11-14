package openrouter

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

type caseSettings struct {
	BaseURL       string            `json:"baseURL"`
	APIKey        *string           `json:"apiKey"`
	Headers       map[string]string `json:"headers"`
	AppName       string            `json:"appName"`
	AppURL        string            `json:"appUrl"`
	APIKeys       *jsjson.Object    `json:"api_keys"`
	Compatibility string            `json:"compatibility"`
	ExtraBody     *jsjson.Object    `json:"extraBody"`
}

func TestOpenRouterGolden(t *testing.T) {
	for _, c := range golden.Load(t, "openrouter") {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			var cs caseSettings
			c.Field("settings", &cs)
			var chat ChatSettings
			c.Field("chatSettings", &chat)
			p := New(Settings{
				APIKey: cs.APIKey, BaseURL: cs.BaseURL, Headers: cs.Headers, AppName: cs.AppName, AppURL: cs.AppURL,
				APIKeys: cs.APIKeys, Compatibility: cs.Compatibility, ExtraBody: cs.ExtraBody, Fetch: fetch,
				Getenv: func(string) (string, bool) { return "", false },
				// The generator pins Math.random to 0, so every id is this.
				GenerateID: func() string { return "0000000000000000" },
			})
			golden.Compare(t, "openrouter", c.Name, golden.RunModel(t, p.Chat(c.String("modelId"), chat), c, rec))
		})
	}
}
