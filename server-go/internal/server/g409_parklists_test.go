package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
)

// G409: before a park, the Node still up is asked for each plugin list
// Go holds no answer for under the current key, and only for those.
func TestG409ParkFillsMissingLists(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("ALMA_PLUGINS_DIR", dir)
	t.Setenv("ALMA_NODE_PARK_FILL_LISTS", "")
	g46Plugin(t, dir, "auth", `"providers:manage"`)
	db, err := store.Open(filepath.Join(data, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(g46Schema); err != nil {
		t.Fatal(err)
	}
	plugins.IdleEntries(ctx, db, dir, plugins.IdleBoot(ctx, db, dir))

	var mu sync.Mutex
	var asked []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		item := map[string]any{"id": strings.TrimPrefix(r.URL.Path, "/__alma_go/")}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{item}, "count": 1, "settled": true})
	}))
	t.Cleanup(node.Close)
	s := &Server{cfg: Config{DataDir: data}, db: db}
	s.Bridge = nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "")
	s.Settings = &settings.Service{DB: s.DB}
	oldUp := pluginListNodeUp
	pluginListNodeUp = func(*Server) bool { return false } // no refresh of its own
	t.Cleanup(func() { pluginListNodeUp = oldUp })
	s.dormantSetup()
	t.Cleanup(func() { plugins.SetLiveFile("") })
	w := httptest.NewRecorder()
	s.servePluginLive(w, httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader(`{"plugins":[{"id":"auth","live":[]}]}`)))
	if w.Code != 200 {
		t.Fatalf("report: %d", w.Code)
	}
	take := func() string {
		mu.Lock()
		defer mu.Unlock()
		got := strings.Join(asked, " ")
		asked = nil
		return got
	}
	c := s.plugLists

	// Only the provider list is kept (the app's frequent read): the park
	// asks for the model and image lists.
	if _, err := s.Bridge.PluginProviders(ctx); err != nil {
		t.Fatal(err)
	}
	take()
	s.parkPluginLists(ctx)
	if got := take(); got != pluginModelsPath+" "+pluginImageModelsPath {
		t.Fatalf("asked before the park: %q", got)
	}
	for _, p := range []string{pluginProvidersPath, pluginModelsPath, pluginImageModelsPath} {
		if _, _, ok := c.Get(ctx, p); !ok {
			t.Fatalf("%s not kept", p)
		}
	}
	// All kept: nothing to ask.
	s.parkPluginLists(ctx)
	if got := take(); got != "" {
		t.Fatalf("asked with every list kept: %q", got)
	}
	// A key change while Node was not up dropped them all.
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"plugin-provider-auth":{"token":"t2"}}')`); err != nil {
		t.Fatal(err)
	}
	s.parkPluginLists(ctx)
	if got := take(); got != pluginProvidersPath+" "+pluginModelsPath+" "+pluginImageModelsPath {
		t.Fatalf("asked after a key change: %q", got)
	}
	// The kill switch.
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"plugin-provider-auth":{"token":"t3"}}'`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_NODE_PARK_FILL_LISTS", "1")
	s.parkPluginLists(ctx)
	if got := take(); got != "" {
		t.Fatalf("asked under the kill switch: %q", got)
	}
	// A live plugin: nothing would be kept, nothing is asked.
	t.Setenv("ALMA_NODE_PARK_FILL_LISTS", "")
	s.servePluginLive(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader(`{"plugins":[{"id":"auth","live":["tools.register"]}]}`)))
	s.parkPluginLists(ctx)
	if got := take(); got != "" {
		t.Fatalf("asked with a live plugin: %q", got)
	}
}
