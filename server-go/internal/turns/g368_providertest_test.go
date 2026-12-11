package turns

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

// TestG368ProviderTestSession: testProvider's opencode-go model runs in the
// session alma-provider-test-<id>, as server.ts getAIModel is given it.
func TestG368ProviderTestSession(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url") values ('ocg','OCG','sk','https://example.invalid/v1')`); err != nil {
		t.Fatal(err)
	}
	r := New(newFakeBridge(), func() *sqlDB { return db }, &fakeThreads{})
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	for _, c := range []struct{ typ, want string }{{"opencode-go", "alma-provider-test-ocg"}, {"deepseek", ""}} {
		var got []string
		fetch := func(req *http.Request) (*http.Response, error) {
			got = append(got, req.Header.Get("x-opencode-session"))
			return nil, errB6Stop
		}
		m, err := r.CompletionModelWith(fetch, "ocg", "m", &nodebridge.TurnProvider{Type: c.typ}, false)
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
		if len(got) != 1 || got[0] != c.want {
			t.Fatalf("%s: sessions %q, want %q", c.typ, got, c.want)
		}
	}
}
