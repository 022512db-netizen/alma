package toolanalysis

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

const schema = `
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT);
CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT, type TEXT NOT NULL, models TEXT NOT NULL DEFAULT '[]',
	available_models TEXT NOT NULL DEFAULT '[]', api_key TEXT NOT NULL, base_url TEXT, enabled INTEGER NOT NULL DEFAULT 1,
	acp_args TEXT, acp_mcp_server_ids TEXT, acp_model_mapping TEXT, created_at TEXT NOT NULL);`

type fixture struct {
	reg        *router.Registry
	db         *sql.DB
	owned      bool
	pricingErr error
}

func setup(t *testing.T) *fixture {
	f := &fixture{db: routetest.DB(t, schema), owned: true}
	f.reg = router.New("")
	(&Route{
		DB:    func() *sql.DB { return f.db },
		Gen:   &toolgen.Service{DB: func() *sql.DB { return f.db }},
		Relay: func() (bool, bool) { return false, f.owned },
		Pricing: func(context.Context, string, string) (any, error) {
			return nil, f.pricingErr
		},
	}).Register(f.reg)
	return f
}

func TestRouteBadRequests(t *testing.T) {
	f := setup(t)
	f.db.Exec(`INSERT INTO app_settings VALUES ('default', '{"toolModel":{"model":""}}', '', '')`)
	f.db.Exec(`INSERT INTO providers (id, type, api_key, created_at, enabled) VALUES ('off', 'openai', 'k', '2024', 0)`)
	f.db.Exec(`INSERT INTO providers (id, type, api_key, created_at, enabled) VALUES ('two', 'openai', 'k', '2024', 2)`)
	for _, c := range []struct{ body, want string }{
		{`{"model":"plugin:x:m"}`, `{"error":"Invalid tool model format"}`},
		{`{"model":"nocolon"}`, `{"error":"Invalid tool model format"}`},
		{`{"model":"ghost:m"}`, `{"error":"Tool model provider not found, disabled, or not authenticated"}`},
		{`{"model":"off:m"}`, `{"error":"Tool model provider not found, disabled, or not authenticated"}`},
		{`{"model":"two:m"}`, `{"error":"Tool model provider not found, disabled, or not authenticated"}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, f.reg, "POST", "/api/tool-model/test", c.body, 400)); got != c.want {
			t.Errorf("%s: %s", c.body, got)
		}
	}
}

func TestRouteDefers(t *testing.T) {
	f := setup(t)
	f.db.Exec(`INSERT INTO providers (id, type, api_key, created_at) VALUES ('p', 'openai', 'k', '2024')`)
	f.db.Exec(`INSERT INTO providers (id, type, api_key, created_at, models) VALUES ('bad', 'openai', 'k', '2024', '[oops')`)
	deferred := func(name, body string) {
		t.Helper()
		if _, err := routetest.Do(t, f.reg, "POST", "/api/tool-model/test", body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: want defer, got %v", name, err)
		}
	}
	deferred("empty body", ``)
	deferred("non-JSON body", `nope`)
	deferred("non-string model", `{"model":5}`)
	// No configured model: auto-detection with no database provider is Node's.
	deferred("auto-detect", `{}`)
	deferred("plugin provider", `{"model":"plugin:pl:prov:m"}`)
	deferred("bad JSON column", `{"model":"bad:m"}`)
	f.owned = false
	deferred("relay owned by Node", `{"model":"p:m"}`)
	f.owned = true
	f.pricingErr = errors.New("bridge down")
	deferred("pricing failed", `{"model":"p:m"}`)
}
