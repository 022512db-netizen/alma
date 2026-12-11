package turns

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/store"
)

// G338: a model on a key route is built with the route's key (Node's
// providerForModel), on the typed and the raw custom builds; another model
// keeps the provider's own; a key only Node opens is an error, not the
// provider's key sent in its place.
func TestG338ModelKeyRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text, "key_routes" text)`); err != nil {
		t.Fatal(err)
	}
	electron := "enc:" + base64.StdEncoding.EncodeToString([]byte("v10xxxxxxxxxxxxxxxxxxxxxxxxxxxx"))
	routes := `[{"id":"a","apiKey":"plain:` + base64.StdEncoding.EncodeToString([]byte("route-key")) + `","models":[],"modelPatterns":["claude-*"]},{"id":"b","apiKey":"` + electron + `","models":["locked"]}]`
	if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url","available_models","key_routes") values ('p','GW','own-key','http://x.invalid/v1','[]',?)`, routes); err != nil {
		t.Fatal(err)
	}
	old := providers.KeyRoutesKey
	t.Cleanup(func() { providers.KeyRoutesKey = old })
	providers.KeyRoutesKey = func() string { return base64.StdEncoding.EncodeToString(make([]byte, 32)) } // made up
	r := New(newFakeBridge(), func() *sqlDB { return db }, &fakeThreads{})
	var auth string
	fetch := func(req *http.Request) (*http.Response, error) {
		auth = req.Header.Get("Authorization")
		return nil, errB6Stop
	}
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	for _, raw := range []bool{false, true} {
		for model, want := range map[string]string{"claude-sonnet-5": "Bearer route-key", "gpt-5": "Bearer own-key"} {
			auth = ""
			p := &nodebridge.TurnPrepareResponse{ProviderID: "p", ModelID: model, Provider: &nodebridge.TurnProvider{Type: "custom"}, CustomRaw: raw}
			m, err := r.dbModelWith(p, fetch, func(string, string) string { return "" })
			if err != nil {
				t.Fatal(raw, model, err)
			}
			_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
			if auth != want {
				t.Errorf("raw=%v %s: %q, want %q", raw, model, auth, want)
			}
		}
	}
	p := &nodebridge.TurnPrepareResponse{ProviderID: "p", ModelID: "locked", Provider: &nodebridge.TurnProvider{Type: "custom"}}
	if _, err := r.dbModelWith(p, fetch, func(string, string) string { return "" }); !errors.Is(err, providers.ErrKeyRouteNodeOnly) {
		t.Errorf("node-only key: %v", err)
	}
}
