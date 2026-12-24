package turns

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

// A chat turn on a custom provider sends the model's own headers, its Extra
// Body and its provider options, whatever the API format (Discord: 小布haly).
func TestCustomChatSendsModelOverrides(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	avail := `[{"id":"other","extraBody":"{\"wrong\":1}"},{"id":"m","customHeaders":"{\"X-B\":\"model\"}","extraBody":"{\"chat_template_kwargs\":{\"enable_thinking\":false}}"}]`
	name := "My.Proxy"
	for _, format := range []string{"openai-chat", "openai-responses", "anthropic"} {
		if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url","custom_headers","api_format","available_models") values (?,?,?,?,?,?,?)`,
			format, name, "sk", "http://x.invalid/v1", `{"X-A":"prov","X-B":"prov"}`, format, avail); err != nil {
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
		tp := &nodebridge.TurnProvider{Type: "custom", Name: name, APIFormat: format}
		send := func(modelID string) {
			t.Helper()
			got, body = nil, ""
			m, err := r.dbModelWith(&nodebridge.TurnPrepareResponse{ProviderID: format, ModelID: modelID, Provider: tp}, fetch, func(string, string) string { return "" })
			if err != nil {
				t.Fatal(err)
			}
			opts := provider.ProviderOptions{}
			opts["My"] = jsjson.Obj("enable_thinking", false)
			max := 5
			_, _ = m.DoStream(context.Background(), provider.CallOptions{
				Prompt:          provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}},
				MaxOutputTokens: &max,
				ProviderOptions: opts,
			})
			if got == nil {
				t.Fatalf("%s: no request", format)
			}
		}
		send("m")
		if a, b := got.Header.Get("X-A"), got.Header.Get("X-B"); a != "prov" || b != "model" {
			t.Errorf("%s: headers X-A=%q X-B=%q", format, a, b)
		}
		if !strings.Contains(body, `"chat_template_kwargs":{"enable_thinking":false}`) || strings.Contains(body, "wrong") {
			t.Errorf("%s: body %s", format, body)
		}
		if format == "openai-chat" && !strings.Contains(body, `"enable_thinking":false,`) && !strings.Contains(body, `,"enable_thinking":false`) {
			t.Errorf("%s: provider options missing: %s", format, body)
		}
		send("unlisted")
		if b := got.Header.Get("X-B"); b != "prov" || strings.Contains(body, "chat_template_kwargs") {
			t.Errorf("%s: another model got the overrides: X-B=%q %s", format, b, body)
		}
	}
}
