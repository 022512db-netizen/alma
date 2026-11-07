package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The updater's proxy follows network.proxy, with the login in the URL
// (Go sends it as Proxy-Authorization), and the environment otherwise.
func TestC3UpdProxy(t *testing.T) {
	set := herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: "proxy.lan", Port: 3128, Username: "u", Password: "p w"}
	f := c3UpdProxy(func() herdr.RemoteProxySettings { return set })
	req, _ := http.NewRequest("GET", "https://updates.alma.now/feed.json", nil)
	u, err := f(req)
	if err != nil || u == nil || u.Host != "proxy.lan:3128" || u.User.Username() != "u" {
		t.Fatalf("proxy %v, %v", u, err)
	}
	if pw, _ := u.User.Password(); pw != "p w" {
		t.Fatalf("password %q", pw)
	}
	// Off: whatever the environment says (ProxyFromEnvironment reads it
	// once per process, so compare with it rather than set it here).
	set.Enabled = false
	u, err = f(req)
	want, _ := http.ProxyFromEnvironment(req)
	if err != nil || fmt.Sprint(u) != fmt.Sprint(want) {
		t.Fatalf("env proxy %v, want %v (%v)", u, want, err)
	}
}

// The OS's login item wins over general.autoStart.
func TestC3LoginItemApply(t *testing.T) {
	a := &App{settingsTree: map[string]any{"general": map[string]any{"autoStart": true, "language": "en"}}}
	a.sw.begin(a.settingsTree)
	a.c3LoginApply(false)
	g := a.settingsTree["general"].(map[string]any)
	if truthy(g["autoStart"]) || g["language"] != "en" {
		t.Fatalf("general %v", g)
	}
	if a.sw.on("general.autoStart") || a.sw.dirty() {
		t.Fatal("open settings window not refreshed, or left dirty")
	}
	a.c3LoginApply(true)
	if !truthy(a.settingsTree["general"].(map[string]any)["autoStart"]) || !a.sw.on("general.autoStart") {
		t.Fatal("login item on not reflected")
	}
}

// app.willQuit: the first quit waits on the hooks, a cancel keeps the app,
// and once they let it go the next quit falls through.
func TestC3WillQuit(t *testing.T) {
	var s c3QuitState
	if d, st := s.begin(); !d || !st {
		t.Fatal("first quit not deferred")
	}
	if d, st := s.begin(); !d || st {
		t.Fatal("a second quit while the hooks run must wait, not rerun them")
	}
	if s.end(api.C3WillQuit{Hooks: 1, Cancel: true}, nil) {
		t.Fatal("cancel ignored")
	}
	if d, st := s.begin(); !d || !st {
		t.Fatal("after a cancel the next quit asks again")
	}
	if !s.end(api.C3WillQuit{}, errors.New("404")) {
		t.Fatal("a server error must not keep the app")
	}
	if d, _ := s.begin(); d {
		t.Fatal("settled quit deferred again")
	}

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/hooks/app-will-quit" {
			http.NotFound(w, r)
			return
		}
		hits++
		_ = json.NewEncoder(w).Encode(map[string]any{"hooks": 2, "cancel": true})
	}))
	defer srv.Close()
	r, err := api.NewClient(srv.URL).C3AppWillQuit(context.Background())
	if err != nil || r.Hooks != 2 || !r.Cancel || hits != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}
