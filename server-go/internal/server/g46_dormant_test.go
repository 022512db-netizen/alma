package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
)

const g46Schema = `
CREATE TABLE plugins (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, version TEXT NOT NULL, description TEXT NOT NULL,
	author TEXT NOT NULL, icon TEXT, source TEXT NOT NULL, source_path TEXT NOT NULL, install_url TEXT,
	manifest TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, settings TEXT NOT NULL DEFAULT '{}',
	installed_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE plugin_permissions (
	id TEXT PRIMARY KEY, plugin_id TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
	permission TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pending', granted_at TEXT,
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(plugin_id, permission)
);
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);`

func g46Plugin(t *testing.T, dir, id, perms string) {
	t.Helper()
	d := filepath.Join(dir, id)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	m := fmt.Sprintf(`{"id":%q,"name":"P","version":"1.0.0","description":"d","author":{"name":"Ann"},"main":"main.js","engines":{"alma":">=0.1"},"type":"tool","permissions":[%s]}`, id, perms)
	if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.js"), []byte("module.exports = {}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// G46b: Node's liveness report, and the list answers kept under the key
// of what a dormant plugin's lists depend on outside Node.
func TestG46DormantLists(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("ALMA_PLUGINS_DIR", dir)
	g46Plugin(t, dir, "auth", `"providers:manage"`)
	g46Plugin(t, dir, "hooky", "")
	db, err := store.Open(filepath.Join(data, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(g46Schema); err != nil {
		t.Fatal(err)
	}
	// The boot scan writes the rows Node's loadPlugins would.
	if _, ok := plugins.IdleEntries(ctx, db, dir, plugins.IdleBoot(ctx, db, dir)); ok {
		t.Fatal("enabled plugins answered idle")
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM plugins`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("presync: %d %v", rows, err)
	}
	s := &Server{cfg: Config{DataDir: data}, db: db}
	s.Bridge = nodebridge.New(func() string { return "127.0.0.1:1" }, "")
	s.Settings = &settings.Service{DB: s.DB}
	oldDelay := dormantRefreshDelay
	dormantRefreshDelay = 0
	t.Cleanup(func() { dormantRefreshDelay = oldDelay })
	s.dormantSetup()
	t.Cleanup(func() { plugins.SetLiveFile("") })
	if s.plugLists == nil {
		t.Fatal("no cache")
	}

	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.servePluginLive(w, httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader(body)))
		if w.Code != 200 || w.Body.String() != `{"ok":true}` {
			t.Fatalf("report: %d %s", w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	s.servePluginLive(w, httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader("{")))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad body: %d", w.Code)
	}
	post(`{"plugins":[{"id":"auth","live":[]},{"id":"hooky","live":["events.on"]}],"commands":[{"id":"auth.login","pluginId":"auth","title":"Log in"}]}`)
	if _, err := os.Stat(filepath.Join(data, pluginLiveFile)); err != nil {
		t.Fatal(err)
	}
	set := plugins.ReadSet(ctx, db, dir)
	if set.NodeFree() || !reflect.DeepEqual(set.Dormant(), []string{"auth"}) {
		t.Fatalf("one live: %+v", set)
	}

	c := s.plugLists
	const p = "/__alma_go/plugin-providers"
	list := []any{map[string]any{"id": "auth"}}
	// A live plugin: nothing is kept.
	c.Put(ctx, p, list, 1)
	if _, _, ok := c.Get(ctx, p); ok {
		t.Fatal("kept with a live plugin")
	}
	if _, err := db.Exec(`UPDATE plugins SET enabled = 0 WHERE id = 'hooky'`); err != nil {
		t.Fatal(err)
	}
	if set = plugins.ReadSet(ctx, db, dir); !set.NodeFree() {
		t.Fatalf("all dormant: %+v", set)
	}
	if _, _, ok := c.Get(ctx, p); ok {
		t.Fatal("nothing kept yet")
	}
	c.Put(ctx, p, list, 1)
	got, n, ok := c.Get(ctx, p)
	if !ok || n != 1 || !reflect.DeepEqual(got, []any{map[string]any{"id": "auth"}}) {
		t.Fatalf("kept: %v %d %v", got, n, ok)
	}
	if _, _, ok := c.Get(ctx, "/__alma_go/plugin-models"); ok {
		t.Fatal("another path")
	}
	// Read back from the file, as the next launch does.
	c2 := &pluginListCache{s: s, path: c.path}
	if got, n, ok := c2.Get(ctx, p); !ok || n != 1 || len(got) != 1 {
		t.Fatalf("reloaded: %v %d %v", got, n, ok)
	}
	// Node's answers parse into *jsonx.Object; they are written and read
	// back whole, not as {} (Discord: ajia).
	const pm = "/__alma_go/plugin-models"
	model := jsonx.NewObject()
	model.Set("id", "plugin:auth:m1")
	model.Set("name", "M1")
	c.Put(ctx, pm, []any{model}, 1)
	raw, err := os.ReadFile(c.path)
	if err != nil || !strings.Contains(string(raw), `"plugin:auth:m1"`) {
		t.Fatalf("file: %s %v", raw, err)
	}
	c3 := &pluginListCache{s: s, path: c.path}
	got, _, ok = c3.Get(ctx, pm)
	if !ok || len(got) != 1 || jsonx.MarshalString(got[0]) != `{"id":"plugin:auth:m1","name":"M1"}` {
		t.Fatalf("models reloaded: %v %v", got, ok)
	}
	// A file an older build wrote, all {}: not kept.
	if f, ok := parsePluginLists([]byte(`{"key":"k","lists":{"` + pm + `":{"list":[{},{}],"count":2}}}`)); !ok || len(f.Lists) != 0 {
		t.Fatalf("old file: %+v %v", f, ok)
	}

	// A plugin-provider setting is part of the key; other settings are not.
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"theme":"dark"}')`); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.Get(ctx, p); !ok {
		t.Fatal("an unrelated setting voided the lists")
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"theme":"dark","plugin-provider-auth":{"on":true}}'`); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.Get(ctx, p); ok {
		t.Fatal("a plugin-provider setting kept the lists")
	}
	c.Put(ctx, p, list, 1)
	if _, _, ok := c.Get(ctx, p); !ok {
		t.Fatal("kept again")
	}
	// The plugin's settings row too.
	if _, err := db.Exec(`UPDATE plugins SET settings = '{"x":1}' WHERE id = 'auth'`); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.Get(ctx, p); ok {
		t.Fatal("plugin settings")
	}

	// Live again: a Put drops the file.
	post(`{"plugins":[{"id":"auth","live":["tools.register"]}]}`)
	c.Put(ctx, p, list, 1)
	if _, err := os.Stat(c.path); !os.IsNotExist(err) {
		t.Fatalf("file kept: %v", err)
	}

	// The kill switch.
	t.Setenv("ALMA_NODE_GEN_LAZY_DORMANT", "1")
	if c.key(ctx) != "" {
		t.Fatal("key under the kill switch")
	}
}
