package google

import (
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
)

type caseSettings struct {
	BaseURL string            `json:"baseURL"`
	Headers map[string]string `json:"headers"`
	Name    string            `json:"name"`
	APIKey  *string           `json:"apiKey"`
}

func TestGoogleGolden(t *testing.T) {
	for _, c := range golden.Load(t, "google") {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			var s caseSettings
			c.Field("settings", &s)
			key := "test-key"
			if s.APIKey != nil {
				key = *s.APIKey
			}
			n := 0
			p := New(Settings{
				APIKey:  &key,
				BaseURL: s.BaseURL,
				Headers: s.Headers,
				Name:    s.Name,
				Fetch:   fetch,
				GenerateID: func() string {
					id := fmt.Sprintf("id-%d", n)
					n++
					return id
				},
				Getenv: func(string) (string, bool) { return "", false },
			})
			modelID := c.String("modelId")
			if modelID == "" {
				modelID = "gemini-2.5-flash"
			}
			got := golden.RunModel(t, p.LanguageModel(modelID), c, rec)
			golden.Compare(t, "google", c.Name, got)
		})
	}
}
