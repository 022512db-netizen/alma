package azure

import (
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/provider"
)

type caseSettings struct {
	ResourceName           string            `json:"resourceName"`
	BaseURL                string            `json:"baseURL"`
	APIKey                 *string           `json:"apiKey"`
	Headers                map[string]string `json:"headers"`
	APIVersion             string            `json:"apiVersion"`
	UseDeploymentBasedURLs bool              `json:"useDeploymentBasedUrls"`
}

func caseProvider(t *testing.T, c golden.Case) (*Provider, *golden.Recorder) {
	var s caseSettings
	c.Field("settings", &s)
	env := map[string]string{}
	c.Field("env", &env)
	fetch, rec := golden.Serve(t, c)
	return New(Settings{
		ResourceName: s.ResourceName, BaseURL: s.BaseURL, APIKey: s.APIKey, Headers: s.Headers,
		APIVersion: s.APIVersion, UseDeploymentBasedURLs: s.UseDeploymentBasedURLs, Fetch: fetch,
		Getenv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
	}), rec
}

func runCases(t *testing.T, chat bool) {
	n := 0
	for _, c := range golden.Load(t, "azure") {
		if (c.String("api") == "chat") != chat {
			continue
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			p, rec := caseProvider(t, c)
			var model provider.LanguageModel
			switch c.String("api") {
			case "chat":
				model = p.Chat(c.String("modelId"))
			case "responses":
				model = buildOrSkip(t, func() provider.LanguageModel { return p.Responses(c.String("modelId")) })
			default:
				model = buildOrSkip(t, func() provider.LanguageModel { return p.LanguageModel(c.String("modelId")) })
			}
			golden.Compare(t, "azure", c.Name, golden.RunModel(t, model, c, rec))
		})
	}
	if n == 0 {
		t.Fatal("no cases")
	}
}

// buildOrSkip fails (not panics) while the Responses model is a placeholder.
func buildOrSkip(t *testing.T, f func() provider.LanguageModel) (m provider.LanguageModel) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("responses model unavailable: %v", fmt.Sprint(r))
		}
	}()
	return f()
}

// TestAzureGolden covers the chat cases (URL building, api-key header,
// settings errors).
func TestAzureGolden(t *testing.T) { runCases(t, true) }

// TestAzureResponsesGolden covers the Responses wiring (azure.responses,
// languageModel = responses); it depends on openai.NewResponsesModel.
func TestAzureResponsesGolden(t *testing.T) { runCases(t, false) }
