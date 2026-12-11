package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// G372: a theme a plugin's code registers while it activates is reported
// as data; Go serves it (first, as the code runs before the manifest's
// auto-register) and the plugin stays dormant.
func TestG372CodeThemes(t *testing.T) {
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
	deferred := func(target, why string) {
		t.Helper()
		if _, err := routetest.Do(t, reg, http.MethodGet, target, ""); err == nil || httpx.DeferWhy(err) != why {
			t.Fatalf("%s: %v (why %q), want Node's (%q)", target, err, httpx.DeferWhy(err), why)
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
	bootNeed := func(want string) {
		t.Helper()
		set := plugins.ReadSet(ctx, db, dir)
		why := ""
		if !set.NodeFree() {
			why = set.HooksWhy
		}
		if why != want {
			t.Fatalf("boot why %q, want %q", why, want)
		}
	}

	const night = `{"name":"night","displayName":"Night","type":"dark","colors":{"background":"#0a0a0a","primary":"#0b0b0b"},"description":"Late"}`
	const nightInfo = `{"id":"cat:night","pluginId":"cat","name":"night","displayName":"Night","type":"dark","description":"Late","author":"Ann","previewColors":["#0a0a0a","#0b0b0b",null,null,null,null]}`
	const nightFull = `{"id":"cat:night","pluginId":"cat","name":"night","displayName":"Night","type":"dark","colors":{"background":"#0a0a0a","primary":"#0b0b0b"},"description":"Late","author":"Ann","previewColors":["#0a0a0a","#0b0b0b",null,null,null,null]}`
	wantList := strings.Replace(g361GoldList, `{"themes":[`, `{"themes":[`+nightInfo+",", 1)
	wantList = strings.Replace(wantList, `"darkThemes":[`, `"darkThemes":[`+nightInfo+",", 1)

	// A Node before G372 counted the code's theme: live.
	report(`{"manifestThemes":true,"plugins":[{"id":"cat","live":["ui.theme.register"]},{"id":"sun","live":[]}],"commands":[]}`)
	bootNeed("theme")
	deferred("/api/plugin-themes", "plugin hooks")
	// A G372 Node reports it as data: dropped once, served by Go.
	report(`{"manifestThemes":true,"codeThemes":true,"plugins":[{"id":"cat","live":[],"themes":[` + night + `]},{"id":"sun","live":[]}],"commands":[]}`)
	bootNeed("")
	same("/api/plugin-themes", wantList)
	same("/api/plugin-themes/cat:night", nightFull)
	same("/api/plugin-themes/cat:mocha", g361GoldMocha)

	// A theme registered after activate() is still live.
	report(`{"manifestThemes":true,"codeThemes":true,"plugins":[{"id":"cat","live":["ui.theme.register"],"themes":[` + night + `]},{"id":"sun","live":[]}],"commands":[]}`)
	bootNeed("theme")
	deferred("/api/plugin-themes", "plugin hooks")
}

// G372: what Go cannot build as Node does stays Node's.
func TestG372CodeThemeShapes(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "plugins")
	t.Setenv("ALMA_USER_DATA_DIR", data)
	t.Setenv("ALMA_PLUGINS_DIR", dir)
	head := `"version":"1.0.0","main":"main.js","engines":{"alma":">=0.1"},"type":"theme"`
	g361Plugin(t, dir, "cat", `{"id":"cat","name":"Cat",`+head+`,"description":"Cat","author":"Ann"}`)
	plugins.SetLiveFile(filepath.Join(data, pluginLiveFile))
	t.Cleanup(func() { plugins.SetLiveFile("") })
	db, err := store.Open(filepath.Join(data, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(g46Schema); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		themes string
		ok     bool
	}{
		{`{"name":"a","displayName":"A","type":"light","colors":{}}`, true},
		{`{"name":"a","displayName":"A","type":"light","colors":{"background":1}}`, false},
		{`{"name":"a","displayName":"A","type":"light","colors":[]}`, false},
		{`{"name":"a","displayName":"A","type":"light"}`, false},
		{`{"name":"a","displayName":"A","type":"light","colors":{},"description":5}`, false},
		{`{"name":"a","displayName":"A","type":"light","colors":{}},{"name":"a","displayName":"B","type":"dark","colors":{}}`, false},
	} {
		if err := plugins.NoteLive(dir, []plugins.LiveReport{{ID: "cat", Live: []string{}, Themes: g372Raw(c.themes), CodeThemes: true}}, nil); err != nil {
			t.Fatal(err)
		}
		set := plugins.ReadSet(context.Background(), db, dir)
		if len(set.Dormant()) != 1 {
			t.Fatalf("dormant %v", set.Dormant())
		}
		_, ok := plugins.DormantThemes(set)
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v", c.themes, ok, c.ok)
		}
	}
}

func g372Raw(list string) []json.RawMessage {
	v, err := jsonx.Parse([]byte("[" + list + "]"))
	if err != nil {
		panic(err)
	}
	var out []json.RawMessage
	for _, x := range v.([]any) {
		out = append(out, json.RawMessage(jsonx.MarshalString(x)))
	}
	return out
}
