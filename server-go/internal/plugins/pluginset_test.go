package plugins

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestReadSet(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "plugins")

	// No directory, then an empty one: known empty, no database needed.
	for range 2 {
		s := ReadSet(ctx, nil, dir)
		if !s.Empty() || !s.NoProviders() || s.TouchesTurn("plugin:x:y:z") || s.TouchesTurn("openai:gpt") {
			t.Fatalf("no plugins: %+v", s)
		}
		_ = os.MkdirAll(dir, 0o755)
	}

	writePlugin(t, dir, "ui-only", "1.0.0", `,"permissions":["notifications"]`)
	// Plugins on disk without the database: unknown.
	if s := ReadSet(ctx, nil, dir); s.Known || s.NoProviders() || !s.TouchesTurn("openai:gpt") {
		t.Fatalf("no database: %+v", s)
	}

	db := routetest.DB(t, schemaSQL)
	// A new plugin (no row) is enabled; hooks only.
	s := ReadSet(ctx, db, dir)
	if !s.Known || !reflect.DeepEqual(s.Enabled, []string{"ui-only"}) || s.Providers || s.Tools || !s.Hooks || !s.NoProviders() || !s.TouchesTurn("openai:gpt") {
		t.Fatalf("ui plugin: %+v", s)
	}

	writePlugin(t, dir, "prov", "1.0.0", `,"permissions":["providers:manage","tools:register"]`)
	if err := presync(ctx, db, mustList(t, dir)); err != nil {
		t.Fatal(err)
	}
	s = ReadSet(ctx, db, dir)
	if !s.Providers || !s.Tools || s.NoProviders() || len(s.Enabled) != 2 {
		t.Fatalf("provider plugin: %+v", s)
	}

	// A revoked providers:manage record wins over the manifest.
	if err := upsertPermission(ctx, db, "prov", "providers:manage", "denied", nil); err != nil {
		t.Fatal(err)
	}
	if s = ReadSet(ctx, db, dir); s.Providers || !s.Tools {
		t.Fatalf("revoked: %+v", s)
	}
	if err := upsertPermission(ctx, db, "prov", "providers:manage", "granted", strPtr(nowISO())); err != nil {
		t.Fatal(err)
	}

	// Disabled in the database: out of the set.
	if _, err := db.Exec(`UPDATE plugins SET enabled = 0 WHERE id = 'prov'`); err != nil {
		t.Fatal(err)
	}
	s = ReadSet(ctx, db, dir)
	if s.Providers || s.Tools || !reflect.DeepEqual(s.Enabled, []string{"ui-only"}) {
		t.Fatalf("disabled: %+v", s)
	}
	if _, err := db.Exec(`UPDATE plugins SET enabled = 0`); err != nil {
		t.Fatal(err)
	}
	if s = ReadSet(ctx, db, dir); !s.Empty() || s.TouchesTurn("plugin:prov:p:m") {
		t.Fatalf("all disabled: %+v", s)
	}

	// A manifest Go cannot vouch for (duplicate id): unknown.
	writePlugin(t, filepath.Join(dir, "dup"), "ui-only", "1.0.0", "")
	if err := os.Rename(filepath.Join(dir, "dup", "ui-only"), filepath.Join(dir, "ui-only-2")); err != nil {
		t.Fatal(err)
	}
	if s = ReadSet(ctx, db, dir); s.Known {
		t.Fatalf("duplicate id: %+v", s)
	}
}

func TestSetKill(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_PLUGIN_SET", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if !SetKill() {
			t.Fatal(k)
		}
		t.Setenv(k, "")
	}
	if SetKill() {
		t.Fatal("no switch set")
	}
}

func mustList(t *testing.T, dir string) []*disk {
	t.Helper()
	_, l, err := scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
