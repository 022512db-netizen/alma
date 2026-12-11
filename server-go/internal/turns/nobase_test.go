package turns

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/store"
)

// TestDBModelCustomNoBaseURL (#7): a custom provider without a baseURL, as
// server.ts getAIModel builds it.
//   - openai-chat: createOpenAICompatible's url() is new URL(`${baseURL}${path}`)
//     ("undefined/chat/completions" or "/chat/completions"), a TypeError
//     "Invalid URL" before any fetch.
//   - anthropic: createAnthropic({baseURL: undefined}) → ANTHROPIC_BASE_URL,
//     then https://api.anthropic.com/v1.
//   - openai-responses: createOpenAI({baseURL: null}) → OPENAI_BASE_URL, then
//     https://api.openai.com/v1 (a ” row throws in Node's prepare, before Go).
func TestDBModelCustomNoBaseURL(t *testing.T) {
	for _, k := range []string{"ANTHROPIC_BASE_URL", "OPENAI_BASE_URL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id     string
		base   any
		format string
		max    int
	}{
		{"chat-null", nil, "openai-chat", 0},
		{"chat-empty", "", "openai-chat", 0},
		{"chat-max", nil, "openai-chat", 1},
		{"anthropic", nil, "anthropic", 0},
		{"anthropic-empty", "", "anthropic", 0},
		{"responses", nil, "openai-responses", 0},
	}
	for _, r := range rows {
		if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url","api_format","use_max_completion_tokens") values (?,?,?,?,?,?)`, r.id, "CT", "sk", r.base, r.format, r.max); err != nil {
			t.Fatal(err)
		}
	}
	r := New(newFakeBridge(), func() *sqlDB { return db }, &fakeThreads{})
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	want := map[string]string{
		"anthropic":       "https://api.anthropic.com/v1/messages",
		"anthropic-empty": "https://api.anthropic.com/v1/messages",
		"responses":       "https://api.openai.com/v1/responses",
	}
	for _, row := range rows {
		var urls []string
		fetch := func(req *http.Request) (*http.Response, error) {
			urls = append(urls, req.URL.String())
			return nil, errB6Stop
		}
		m, err := r.CompletionModelWith(fetch, row.id, "m", &nodebridge.TurnProvider{Type: "custom"}, false)
		if err != nil {
			t.Fatalf("%s: %v", row.id, err)
		}
		_, err = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
		if w, ok := want[row.id]; ok {
			if len(urls) != 1 || urls[0] != w {
				t.Fatalf("%s: requests %v, want %s", row.id, urls, w)
			}
			continue
		}
		if len(urls) != 0 || !errors.Is(err, providers.ErrInvalidURL) {
			t.Fatalf("%s: requests %v err %v, want no request and providers.ErrInvalidURL", row.id, urls, err)
		}
	}
}
