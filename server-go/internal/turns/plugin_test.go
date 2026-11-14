package turns

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

var errStop = errors.New("stop")

func TestPluginModelPerSDKType(t *testing.T) {
	key := "k"
	cases := []struct {
		sdk, base, wantPath, wantAuth string
		responses                     bool
	}{
		{"openai", "https://chatgpt.example/backend", "/backend/responses", "Bearer k", true},
		{"openai", "https://api.example/v1", "/v1/responses", "Bearer k", false},
		{"openai-compatible", "https://cursor.example/v1", "/v1/chat/completions", "Bearer k", false},
		{"anthropic", "https://claude.example/v1", "/v1/messages", "", false},
		{"google", "https://gemini.example/v1beta", "/v1beta/models/m:streamGenerateContent", "", false},
	}
	for _, c := range cases {
		var got *http.Request
		fetch := func(r *http.Request) (*http.Response, error) {
			got = r
			return nil, errStop
		}
		p := &nodebridge.TurnPrepareResponse{ProviderID: "plugin:x:y", ModelID: "m", ThreadID: "t1",
			Plugin: &nodebridge.TurnPlugin{SDKType: c.sdk, APIKey: &key, BaseURL: c.base, Headers: map[string]string{"X-Plugin": "1"}, UseResponsesAPI: c.responses}}
		m, err := pluginModel(p, fetch)
		if err != nil {
			t.Fatalf("%s: %v", c.sdk, err)
		}
		_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: provider.Prompt{{Role: "user", Content: []provider.Part{{Type: "text", Text: "hi"}}}}})
		if got == nil {
			t.Fatalf("%s: no request", c.sdk)
		}
		if got.URL.Path != c.wantPath {
			t.Errorf("%s: path %s, want %s", c.sdk, got.URL.Path, c.wantPath)
		}
		if got.Header.Get("X-Plugin") != "1" {
			t.Errorf("%s: plugin headers missing: %v", c.sdk, got.Header)
		}
		if c.wantAuth != "" && got.Header.Get("Authorization") != c.wantAuth {
			t.Errorf("%s: auth %q", c.sdk, got.Header.Get("Authorization"))
		}
		if c.sdk == "anthropic" && got.Header.Get("X-Api-Key") != "k" {
			t.Errorf("anthropic: x-api-key %q", got.Header.Get("X-Api-Key"))
		}
		if c.sdk == "google" && got.Header.Get("X-Goog-Api-Key") != "k" {
			t.Errorf("google: x-goog-api-key %q", got.Header.Get("X-Goog-Api-Key"))
		}
	}
}

type pluginFetchBridge struct {
	*fakeBridge
	thread string
}

func (b *pluginFetchBridge) PluginFetch(threadID string) func(*http.Request) (*http.Response, error) {
	b.thread = threadID
	return func(*http.Request) (*http.Response, error) { return nil, errors.New("via node") }
}

func TestPluginBaseFetch(t *testing.T) {
	b := &pluginFetchBridge{fakeBridge: newFakeBridge()}
	own := func(*http.Request) (*http.Response, error) { return nil, errors.New("own") }
	r := &Runner{Bridge: b, Fetch: own}
	req, _ := http.NewRequest(http.MethodGet, "https://x.example", nil)
	p := &nodebridge.TurnPrepareResponse{ThreadID: "t9", Plugin: &nodebridge.TurnPlugin{SDKType: "openai", Fetch: true}}
	if _, err := r.pluginBaseFetch(p)(req); err == nil || err.Error() != "via node" || b.thread != "t9" {
		t.Fatalf("plugin fetch: %v thread=%q", err, b.thread)
	}
	p.Plugin.Fetch = false
	if _, err := r.pluginBaseFetch(p)(req); err == nil || err.Error() != "own" {
		t.Fatalf("no plugin fetch: %v", err)
	}
	if _, err := r.pluginBaseFetch(&nodebridge.TurnPrepareResponse{})(req); err == nil || !strings.Contains(err.Error(), "own") {
		t.Fatalf("db provider: %v", err)
	}
}
