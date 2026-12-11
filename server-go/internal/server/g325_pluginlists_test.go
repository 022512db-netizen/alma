package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
)

// G325: a key change while Node is up (a plugin's activation writing its
// storage) drops the kept model list with the old key; the Node that is up
// is asked for it again, so the next park still has it.
func TestG325KeyChangeRefetches(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("ALMA_PLUGINS_DIR", dir)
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
	oldDelay, oldUp := dormantRefreshDelay, pluginListNodeUp
	dormantRefreshDelay = 0
	var up atomic.Bool
	up.Store(true)
	pluginListNodeUp = func(*Server) bool { return up.Load() }
	t.Cleanup(func() { dormantRefreshDelay, pluginListNodeUp = oldDelay, oldUp })
	s.dormantSetup()
	t.Cleanup(func() { plugins.SetLiveFile("") })
	w := httptest.NewRecorder()
	s.servePluginLive(w, httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader(`{"plugins":[{"id":"auth","live":[]}]}`)))
	if w.Code != 200 {
		t.Fatalf("report: %d", w.Code)
	}
	c := s.plugLists
	const prov, models, image = "/__alma_go/plugin-providers", "/__alma_go/plugin-models", "/__alma_go/image/plugin-models"
	wait := func(n int) []string {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			mu.Lock()
			got := append([]string(nil), asked...)
			mu.Unlock()
			if len(got) >= n {
				time.Sleep(50 * time.Millisecond) // nothing more follows
				mu.Lock()
				got = append([]string(nil), asked...)
				asked = nil
				mu.Unlock()
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("Node asked %d times, want %d", len(asked), n)
		return nil
	}
	wait(2) // the report's refresh: providers and models, both kept
	for _, p := range []string{prov, models} {
		if _, _, ok := c.Get(ctx, p); !ok {
			t.Fatalf("%s not kept", p)
		}
	}
	if _, err := s.Bridge.ImagePluginModels(ctx); err != nil {
		t.Fatal(err)
	}
	wait(1)

	// The key changes; the next providers read (the app's every few
	// seconds) drops the others, which Node is asked for again.
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"plugin-provider-auth":{"token":"t2"}}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Bridge.PluginProviders(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(wait(4), " "); got != prov+" "+prov+" "+models+" "+image {
		t.Fatalf("asked: %s", got)
	}
	for _, p := range []string{prov, models, image} {
		if _, _, ok := c.Get(ctx, p); !ok {
			t.Fatalf("%s not kept again", p)
		}
	}

	// A Put under the same key asks for nothing; nor does a key change
	// while Node is parked (asking would wake it).
	if _, err := s.Bridge.PluginModels(ctx); err != nil {
		t.Fatal(err)
	}
	wait(1)
	up.Store(false)
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"plugin-provider-auth":{"token":"t3"}}'`); err != nil {
		t.Fatal(err)
	}
	c.Put(ctx, prov, []any{"p"}, 1)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n := len(asked)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("parked Node asked %d times", n)
	}
	if _, _, ok := c.Get(ctx, models); ok {
		t.Fatal("the old key's model list kept")
	}
}
