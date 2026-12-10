package server

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/modelcaps"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/store"
)

// G210: with Node up, a lookup that names no plugin is priced in Go.
func TestG210UsageWoken(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	for _, q := range []string{
		`CREATE TABLE model_capabilities_cache (id TEXT PRIMARY KEY, capabilities TEXT NOT NULL, fetched_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE providers (id TEXT PRIMARY KEY, type TEXT, enabled INTEGER, available_models TEXT)`,
		`INSERT INTO model_capabilities_cache VALUES ('zz-listed', '{"pricing":{"input":1,"output":2}}', '` + now + `', '', '')`,
		`INSERT INTO providers VALUES ('p1', 'openai', 1, '[{"id":"zz-listed"}]')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	caps := &modelcaps.Catalog{DB: func() *sql.DB { return db }, Fetch: func(context.Context, string, [][2]string) (any, error) {
		return nil, errors.New("offline")
	}}
	s := &Server{Child: nodechild.New(nodechild.Config{}), db: db, Caps: caps} // Node up
	ctx := context.Background()

	cases := []struct {
		models, ids []string
		want        bool
	}{
		{[]string{"p1:zz-listed", ""}, []string{"p1", ""}, true},
		{[]string{"plugin:a:b:m"}, nil, false},
		{[]string{"p1:zz-listed"}, []string{"plugin:a:b"}, false},
	}
	for i, c := range cases {
		if got := s.usageInGo(c.models, c.ids); got != c.want {
			t.Fatal(i, got)
		}
	}

	// Priced in Go, the price list loading then loaded.
	ready, _, plugins, err := s.usagePricer(ctx, []string{"p1:zz-listed"}, []string{"p1"})
	if err != nil || ready || len(plugins) != 1 || plugins[0] != nil {
		t.Fatal(ready, plugins, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !caps.Ready() {
		if time.Now().After(deadline) {
			t.Fatal("the catalog never loaded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ready, pricing, _, err := s.usagePricer(ctx, []string{"p1:zz-listed"}, []string{"p1"})
	if err != nil || !ready || len(pricing) != 1 || pricing[0] == nil {
		t.Fatal(ready, pricing, err)
	}
	u, err := jsonx.Parse([]byte(`{"inputTokens":1000000,"outputTokens":1000000}`))
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := s.costOfGo(ctx, "p1:zz-listed", u); !ok || f != 3 {
		t.Fatal(f, ok)
	}
	if _, ok := s.costOfGo(ctx, "plugin:a:b:m", u); ok {
		t.Fatal("plugin model priced in Go with Node up")
	}

	t.Setenv("ALMA_NODE_USAGE_WOKEN", "1")
	if s.usageInGo([]string{"p1:zz-listed"}, nil) {
		t.Fatal("kill switch: in Go")
	}
	s.Child = nodechild.New(nodechild.Config{Lazy: true}) // idle: Go's whatever the switch
	if !s.usageInGo([]string{"plugin:a:b:m"}, nil) {
		t.Fatal("idle: not in Go")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_USAGE", "1")
	if s.usageInGo(nil, nil) {
		t.Fatal("lazy usage off: in Go")
	}
	s.Caps = nil
	t.Setenv("ALMA_NODE_GEN_LAZY_USAGE", "")
	if s.usageInGo(nil, nil) {
		t.Fatal("no catalog: in Go")
	}
}
