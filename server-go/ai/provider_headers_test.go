package ai_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/ai/anthropic"
	"github.com/yetone/alma/server-go/ai/azure"
	"github.com/yetone/alma/server-go/ai/deepseek"
	"github.com/yetone/alma/server-go/ai/google"
	"github.com/yetone/alma/server-go/ai/openai"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/openrouter"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

var errStop = errors.New("stop")

// TestProviderHeaderCaseOverride: in every provider a settings header and a
// per-call header replace the SDK's own header of the same name in any
// letter case — JS's normalizeHeaders keeps the last key in insertion
// order, and settings headers come after the SDK's, call headers after both.
func TestProviderHeaderCaseOverride(t *testing.T) {
	key := "k"
	type tc struct {
		name   string
		sdkKey string // the SDK's own auth header (lowercase)
		model  func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel
	}
	cases := []tc{
		{"openaicompat", "authorization", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return openaicompat.New(openaicompat.Settings{Name: "c", BaseURL: "http://h/v1", APIKey: key, Fetch: f, Headers: h}).ChatModel("m")
		}},
		{"openai-chat", "authorization", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return openai.New(openai.Settings{APIKey: &key, BaseURL: "http://h/v1", Fetch: f, Headers: h}).Chat("m")
		}},
		{"openai-responses", "authorization", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return openai.New(openai.Settings{APIKey: &key, BaseURL: "http://h/v1", Fetch: f, Headers: h}).Responses("m")
		}},
		{"anthropic", "x-api-key", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			b := "http://h/v1"
			p, err := anthropic.New(anthropic.Settings{APIKey: &key, BaseURL: &b, Fetch: f, Headers: h})
			if err != nil {
				panic(err)
			}
			return p.LanguageModel("m")
		}},
		{"google", "x-goog-api-key", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return google.New(google.Settings{APIKey: &key, BaseURL: "http://h/v1beta", Fetch: f, Headers: h}).LanguageModel("m")
		}},
		{"deepseek", "authorization", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return deepseek.New(deepseek.Settings{APIKey: &key, BaseURL: "http://h", Fetch: f, Headers: h}).Chat("m")
		}},
		{"openrouter", "authorization", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return openrouter.New(openrouter.Settings{APIKey: &key, BaseURL: "http://h/api/v1", Fetch: f, Headers: h}).LanguageModel("m")
		}},
		{"azure", "api-key", func(f providerutils.FetchFunc, h map[string]string) provider.LanguageModel {
			return azure.New(azure.Settings{APIKey: &key, BaseURL: "http://h/openai", Fetch: f, Headers: h}).Chat("m")
		}},
	}
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, mode := range []string{"settings", "call"} {
				var seen http.Header
				fetch := func(r *http.Request) (*http.Response, error) {
					seen = r.Header.Clone()
					return nil, errStop
				}
				mixed := map[string]string{toMixed(c.sdkKey): "user", "X-Extra": "1"}
				var m provider.LanguageModel
				opts := provider.CallOptions{Prompt: prompt}
				if mode == "settings" {
					m = c.model(fetch, mixed)
				} else {
					m = c.model(fetch, nil)
					opts.Headers = mixed
				}
				_, _ = m.DoStream(context.Background(), opts)
				if seen == nil {
					t.Fatalf("%s: no request", mode)
				}
				if got := seen.Values(c.sdkKey); len(got) != 1 || got[0] != "user" {
					t.Fatalf("%s: %s = %v, want [user]", mode, c.sdkKey, got)
				}
				if seen.Get("X-Extra") != "1" {
					t.Fatalf("%s: x-extra missing: %v", mode, seen)
				}
			}
		})
	}
}

// toMixed upper-cases the first letter of each dash-separated word.
func toMixed(s string) string {
	b := []byte(s)
	up := true
	for i, c := range b {
		if up && c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
		up = c == '-'
	}
	return string(b)
}
