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
	"github.com/yetone/alma/server-go/internal/store"
)

// G22: the usage-pricing op from Go's catalog and the providers table.
func TestG22IdleUsagePricing(t *testing.T) {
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
		`INSERT INTO providers VALUES ('p1', 'openai', 1, '[{"id":"zz-listed","capabilityOverrides":{"pricing":{"output":5,"cacheRead":0.1}}},{"id":"zz-own","capabilities":{"pricing":{"input":3}}},{"id":"zz-none"}]')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	caps := &modelcaps.Catalog{DB: func() *sql.DB { return db }, Fetch: func(context.Context, string, [][2]string) (any, error) {
		return nil, errors.New("offline")
	}}
	s := &Server{db: db, Caps: caps}
	ctx := context.Background()

	models := []string{"p1:zz-listed", "p1:zz-own", "p1:zz-none", "zz-listed", "", "nobody:zz-own"}
	ready, pricing, plugins, err := s.idleUsagePricing(ctx, models, []string{"p1", "plugin:a:b"})
	if err != nil || ready || jsonx.MarshalString(pricing) != `[null,null,null,null,null,null]` || jsonx.MarshalString(plugins) != `[null,null]` {
		t.Fatalf("cold: %v %v %s %s", err, ready, jsonx.MarshalString(pricing), jsonx.MarshalString(plugins))
	}
	deadline := time.Now().Add(5 * time.Second)
	for !caps.Ready() { // the load the cold call started
		if time.Now().After(deadline) {
			t.Fatal("the catalog never loaded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ready, pricing, plugins, err = s.idleUsagePricing(ctx, models, []string{"p1", "plugin:a:b"})
	want := `[{"input":1,"output":5,"cacheRead":0.1},{"input":3},null,{"input":1,"output":2},null,null]`
	if err != nil || !ready || jsonx.MarshalString(pricing) != want || jsonx.MarshalString(plugins) != `[null,null]` {
		t.Fatalf("warm: %v %v %s %s", err, ready, jsonx.MarshalString(pricing), jsonx.MarshalString(plugins))
	}

	// Shapes JS would treat its own way go to Node.
	if _, err := db.Exec(`UPDATE providers SET available_models = '[{"id":"zz-own","capabilityOverrides":{"pricing":"cheap"}}]'`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.idleUsagePricing(ctx, []string{"p1:zz-own"}, nil); err == nil {
		t.Fatal("a string override answered in Go")
	}
}
