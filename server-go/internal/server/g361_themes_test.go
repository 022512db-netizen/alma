package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
)

// Node's answers for the two plugins below (tsx: pluginManager's
// transformManifestColors and themeManager, registered as context.ts does).
const (
	g361GoldList  = `{"themes":[{"id":"cat:mocha","pluginId":"cat","name":"mocha","displayName":"Mocha","type":"dark","description":"Cat themes","author":"Ann","previewColors":["#111111","#222222","#222222","#a6e3a1","#6c7086","#cdd6f4"]},{"id":"cat:latte","pluginId":"cat","name":"latte","displayName":"Latte","type":"light","description":"Cat themes","author":"Ann","previewColors":["#ffffff","#1e66f5","#1e66f5","#40a02b","#9ca0b0","#1e1e2e"]},{"id":"sun:noon","pluginId":"sun","name":"noon","displayName":"Noon","type":"light","description":"Sun","author":"Bo","previewColors":["#ffffff","#1e66f5","#020202","#40a02b","#9ca0b0","#010101"]}],"darkThemes":[{"id":"cat:mocha","pluginId":"cat","name":"mocha","displayName":"Mocha","type":"dark","description":"Cat themes","author":"Ann","previewColors":["#111111","#222222","#222222","#a6e3a1","#6c7086","#cdd6f4"]}],"lightThemes":[{"id":"cat:latte","pluginId":"cat","name":"latte","displayName":"Latte","type":"light","description":"Cat themes","author":"Ann","previewColors":["#ffffff","#1e66f5","#1e66f5","#40a02b","#9ca0b0","#1e1e2e"]},{"id":"sun:noon","pluginId":"sun","name":"noon","displayName":"Noon","type":"light","description":"Sun","author":"Bo","previewColors":["#ffffff","#1e66f5","#020202","#40a02b","#9ca0b0","#010101"]}],"currentThemeId":null}`
	g361GoldMocha = `{"id":"cat:mocha","pluginId":"cat","name":"mocha","displayName":"Mocha","type":"dark","colors":{"background":"#111111","foreground":"#cdd6f4","card":"#111111","cardForeground":"#cdd6f4","popover":"#111111","popoverForeground":"#cdd6f4","primary":"#222222","primaryForeground":"#111111","secondary":"#a6e3a1","secondaryForeground":"#cdd6f4","muted":"#6c7086","mutedForeground":"#cdd6f4","accent":"#222222","accentForeground":"#cdd6f4","destructive":"#f38ba8","destructiveForeground":"#ffffff","border":"#313244","input":"#313244","ring":"#222222","sidebar":"#666666","sidebarForeground":"#cdd6f4","sidebarPrimary":"#222222","sidebarPrimaryForeground":"#111111","sidebarAccent":"#222222","sidebarAccentForeground":"#cdd6f4","sidebarBorder":"#313244","sidebarRing":"#222222","chart1":"#333333","syntaxKeyword":"#444444"},"description":"Cat themes","author":"Ann","previewColors":["#111111","#222222","#222222","#a6e3a1","#6c7086","#cdd6f4"]}`
	g361GoldNoon  = `{"id":"sun:noon","pluginId":"sun","name":"noon","displayName":"Noon","type":"light","colors":{"background":"#ffffff","foreground":"#010101","card":"#ffffff","cardForeground":"#010101","popover":"#ffffff","popoverForeground":"#010101","primary":"#1e66f5","primaryForeground":"#040404","secondary":"#40a02b","secondaryForeground":"#010101","muted":"#9ca0b0","mutedForeground":"#010101","accent":"#020202","accentForeground":"#010101","destructive":"#d20f39","destructiveForeground":"#ffffff","border":"#ccd0da","input":"#ccd0da","ring":"#1e66f5","sidebar":"#ffffff","sidebarForeground":"#010101","sidebarPrimary":"#1e66f5","sidebarPrimaryForeground":"#ffffff","sidebarAccent":"#020202","sidebarAccentForeground":"#010101","sidebarBorder":"#ccd0da","sidebarRing":"#1e66f5","chatUserBg":"#030303"},"description":"Sun","author":"Bo","previewColors":["#ffffff","#1e66f5","#020202","#40a02b","#9ca0b0","#010101"]}`
)

func g361Plugin(t *testing.T, dir, id, manifest string) {
	t.Helper()
	d := filepath.Join(dir, id)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.js"), []byte("module.exports = { activate() {} }"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// G361: a dormant plugin's manifest themes, answered by Go while Node is
// idle as Node's themeManager would; applying one is Node's.
func TestG361DormantThemes(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("ALMA_USER_DATA_DIR", data)
	t.Setenv("ALMA_PLUGINS_DIR", dir)
	head := `"version":"1.0.0","main":"main.js","engines":{"alma":">=0.1"},"type":"theme"`
	g361Plugin(t, dir, "cat", `{"id":"cat","name":"Cat",`+head+`,"description":"Cat themes","author":{"name":"Ann"},"contributes":{"themes":[`+
		`{"id":"mocha","label":"Mocha","type":"dark","colors":{"background":"#111111","primary":"#222222","chart1":"#333333","error":"","syntaxKeyword":"#444444","extraKey":"#555555","sidebar":"#666666"}},`+
		`{"id":"latte","label":"Latte","type":"light","colors":{}}]}}`)
	g361Plugin(t, dir, "sun", `{"id":"sun","name":"Sun",`+head+`,"description":"Sun","author":"Bo","contributes":{"themes":[`+
		`{"id":"noon","label":"Noon","type":"light","colors":{"foreground":"#010101","accent":"#020202","chatUserBg":"#030303","primaryForeground":"#040404"}}]}}`)
	db, err := store.Open(filepath.Join(data, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(g46Schema); err != nil {
		t.Fatal(err)
	}
	plugins.IdleEntries(ctx, db, dir, plugins.IdleBoot(ctx, db, dir))
	s := &Server{cfg: Config{DataDir: data}, db: db, Child: nodechild.New(nodechild.Config{Lazy: true})}
	s.Bridge = nodebridge.New(func() string { return "" }, "")
	s.Settings = &settings.Service{DB: s.DB}
	oldDelay := dormantRefreshDelay
	dormantRefreshDelay = 0
	t.Cleanup(func() { dormantRefreshDelay = oldDelay })
	s.dormantSetup()
	t.Cleanup(func() { plugins.SetLiveFile("") })
	reg := router.New("")
	s.registerPluginsIdle(reg)
	s.registerPluginsIdleG23(reg)
	report := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.servePluginLive(w, httptest.NewRequest(http.MethodPost, pluginLivePath, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("report: %d %s", w.Code, w.Body)
		}
	}
	deferred := func(method, target, why string) {
		t.Helper()
		if _, err := routetest.Do(t, reg, method, target, ""); err == nil || httpx.DeferWhy(err) != why {
			t.Fatalf("%s %s: %v (why %q), want Node's (%q)", method, target, err, httpx.DeferWhy(err), why)
		}
	}
	same := func(target, want string) {
		t.Helper()
		w, err := routetest.Do(t, reg, http.MethodGet, target, "")
		if err != nil || w.Code != 200 {
			t.Fatalf("%s: %v %d", target, err, w.Code)
		}
		v, perr := jsonx.Parse(w.Body.Bytes())
		if perr != nil || jsonx.MarshalString(v) != want {
			t.Fatalf("%s:\n%s\nwant\n%s", target, w.Body, want)
		}
	}

	// Never reported: Node's.
	deferred(http.MethodGet, "/api/plugin-themes", "plugin hooks") // G369
	const newNode = `{"manifestThemes":true,"plugins":[{"id":"cat","live":[]},{"id":"sun","live":[]}],"commands":[]}`
	report(newNode)
	same("/api/plugin-themes", g361GoldList)
	same("/api/plugin-themes/cat:mocha", g361GoldMocha)
	same("/api/plugin-themes/sun%3Anoon", g361GoldNoon)
	if got := routetest.Want(t, reg, http.MethodGet, "/api/plugin-themes/cat:none", "", http.StatusNotFound); jsonx.MarshalString(got) != `{"error":"Theme not found"}` {
		t.Fatalf("unknown: %s", jsonx.MarshalString(got))
	}
	if got := routetest.Want(t, reg, http.MethodPost, "/api/plugin-themes/cat:none/apply", "", http.StatusNotFound); jsonx.MarshalString(got) != `{"error":"Theme not found"}` {
		t.Fatalf("unknown apply: %s", jsonx.MarshalString(got))
	}
	deferred(http.MethodPost, "/api/plugin-themes/cat:mocha/apply", "plugin theme apply")

	// A report from a Node before G361 counted the manifest's themes:
	// live, and kept so while the files are unchanged.
	report(`{"plugins":[{"id":"cat","live":[]},{"id":"sun","live":["ui.theme.register"]}],"commands":[]}`)
	deferred(http.MethodGet, "/api/plugin-themes", "plugin hooks")
	deferred(http.MethodGet, "/api/plugin-themes/cat:mocha", "")
	report(`{"plugins":[{"id":"cat","live":[]},{"id":"sun","live":[]}],"commands":[]}`)
	deferred(http.MethodGet, "/api/plugin-themes", "plugin hooks")
	// A G361 Node drops that once.
	report(newNode)
	same("/api/plugin-themes", g361GoldList)

	// Node asked for: its themeManager answers.
	s.Child.Demand("test")
	deferred(http.MethodGet, "/api/plugin-themes", "not idle")
	s.Child = nodechild.New(nodechild.Config{Lazy: true})

	// A theme the code registered: live, and kept until the files change.
	report(`{"manifestThemes":true,"plugins":[{"id":"cat","live":["ui.theme.register"]},{"id":"sun","live":[]}],"commands":[]}`)
	deferred(http.MethodGet, "/api/plugin-themes", "plugin hooks")
	report(newNode)
	deferred(http.MethodGet, "/api/plugin-themes", "plugin hooks")
}
