package turns

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

// TestRawCustomModel: a custom provider's preferred subagent model is
// getRawAIModel's — OpenAI-compatible chat whatever the apiFormat, with
// stream_options.include_usage, the model's headers over the provider's,
// a forced User-Agent, max_tokens renamed, then the model's extraBody merged.
func TestRawCustomModel(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	avail := `[{"id":"other"},{"id":"m","customHeaders":"{\"X-B\":\"model\",\"user-agent\":\"ua/1\"}","extraBody":"{\"max_completion_tokens\":7,\"chat_template_kwargs\":{\"enable_thinking\":false}}"}]`
	if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url","custom_headers","use_max_completion_tokens","api_format","available_models") values (?,?,?,?,?,?,?,?)`,
		"p", "CT", "sk", "http://x.invalid/v1", `{"X-A":"prov","X-B":"prov"}`, 1, "anthropic", avail); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url","available_models") values (?,?,?,?,?)`, "bad", "CT", "sk", "http://x.invalid/v1", `{"id":"m"}`); err != nil {
		t.Fatal(err)
	}
	r := New(newFakeBridge(), func() *sqlDB { return db }, &fakeThreads{})
	var got *http.Request
	var body string
	fetch := func(req *http.Request) (*http.Response, error) {
		got = req
		b, _ := io.ReadAll(req.Body)
		body = string(b)
		return nil, errB6Stop
	}
	p := &nodebridge.TurnPrepareResponse{ProviderID: "p", ModelID: "m", Provider: &nodebridge.TurnProvider{Type: "custom"}, CustomRaw: true}
	m, err := r.dbModelWith(p, fetch, func(string, string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	max := 5
	_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt, MaxOutputTokens: &max})
	if got == nil {
		t.Fatal("no request")
	}
	if u := got.URL.String(); u != "http://x.invalid/v1/chat/completions" {
		t.Errorf("url %s", u)
	}
	for k, want := range map[string]string{"X-A": "prov", "X-B": "model", "User-Agent": "ua/1"} {
		if v := got.Header.Get(k); v != want {
			t.Errorf("header %s = %q, want %q", k, v, want)
		}
	}
	for _, want := range []string{`"stream_options":{"include_usage":true}`, `"max_completion_tokens":7`, `"chat_template_kwargs":{"enable_thinking":false}`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"max_tokens"`) {
		t.Errorf("max_tokens kept: %s", body)
	}

	p.ProviderID = "bad"
	if _, err := r.dbModelWith(p, fetch, func(string, string) string { return "" }); err != errRawAvailableModels {
		t.Errorf("non-array availableModels: err %v", err)
	}
}
