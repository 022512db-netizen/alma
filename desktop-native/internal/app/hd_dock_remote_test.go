package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A remote herdr pane's dock reaches that pane's computer: its links to
// localhost open in the dock (which browses through it), its browser
// sessions are its own, its paths are its computer's, and the preview
// server reads its files there — never this computer's of the same path.

func TestArtIsLoopbackURL(t *testing.T) {
	for u, want := range map[string]bool{
		"http://localhost:5173/":     true,
		"http://app.localhost:3000":  true,
		"http://127.0.0.1:8080/x":    true,
		"http://0.0.0.0:3000":        true,
		"http://[::1]:3000/":         true,
		"https://example.com":        false,
		"http://192.168.1.10:3000":   false,
		"http://localhost.evil.com/": false,
		"::not a url":                false,
	} {
		if got := artIsLoopbackURL(u); got != want {
			t.Errorf("artIsLoopbackURL(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestBpSessionKeyPerHost(t *testing.T) {
	if k := bpSessionKey("", "env1"); k != "env1" {
		t.Fatalf("this computer's session key changed: %q", k)
	}
	a, b := bpSessionKey("mac2", "env1"), bpSessionKey("mac3", "env1")
	if a == b || a == "env1" || !strings.HasPrefix(a, "@") {
		t.Fatalf("remote session keys %q %q", a, b)
	}
}

func TestArtSideRemotePane(t *testing.T) {
	a := artConvApp(t)
	a.client = api.NewClient("http://127.0.0.1:1")
	remote := api.NewClient("http://10.0.0.2:2")
	if sd := a.artSide(&artState{threadID: "t1"}); sd.remote {
		t.Fatalf("an Alma thread's dock taken for another computer: %+v", sd)
	}
	if sd := a.artSide(&artState{hd: true, threadID: "hd:local:p1"}); sd.remote {
		t.Fatalf("a local pane's dock taken for another computer: %+v", sd)
	}
	sd := a.artSide(&artState{hd: true, threadID: "hd:mac2:p1", client: remote})
	if !sd.remote || sd.cl != remote || sd.host != "mac2" {
		t.Fatalf("a remote pane's side: %+v", sd)
	}
}

func TestApClientForRemotePane(t *testing.T) {
	a := artConvApp(t)
	a.client = api.NewClient("http://127.0.0.1:1")
	remote := api.NewClient("http://10.0.0.2:2")
	artStatesMu.Lock()
	artHdStates[a] = &artState{hd: true, hdClients: map[string]*api.Client{"mac2": remote}}
	artStatesMu.Unlock()
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })
	if c := a.apClientFor(a.client.Base + "/api/x"); c != a.client {
		t.Fatalf("this computer's URL: %v", c)
	}
	if c := a.apClientFor(remote.Base + "/api/x"); c != remote {
		t.Fatalf("the remote pane's URL: %v", c)
	}
}

// The preview server's folder page for a remote pane reads the remote
// computer; with that computer's client gone it serves nothing rather
// than this computer's file of the same path.
func TestApAbsPageOnRemotePane(t *testing.T) {
	serve := func(who string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, who+":"+r.URL.Query().Get("path"))
		}))
	}
	local, far := serve("local"), serve("remote")
	defer local.Close()
	defer far.Close()
	lc, rc := api.NewClient(local.URL), api.NewClient(far.URL)
	reachable := true
	s := &apServer{pages: map[string]string{}, dirs: map[string]apDir{}, client: func() *api.Client { return lc }}
	s.clientFor = func(u string) *api.Client {
		if reachable && strings.HasPrefix(u, rc.Base+"/") {
			return rc
		}
		return lc
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/d/", s.dir)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s.base = srv.URL
	get := func(u string) (int, string) {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	uLocal, uFar := s.absPageURL("/w/p/a.html"), s.absPageURLOn(rc, "/w/p/a.html")
	if uLocal == uFar {
		t.Fatalf("one folder id for two computers: %q", uLocal)
	}
	if code, body := get(uLocal); code != 200 || body != "local:/w/p/a.html" {
		t.Fatalf("this computer's page: %d %q", code, body)
	}
	if code, body := get(uFar); code != 200 || body != "remote:/w/p/a.html" {
		t.Fatalf("the remote pane's page: %d %q", code, body)
	}
	reachable = false
	if code, body := get(uFar); code != http.StatusNotFound {
		t.Fatalf("remote computer gone, got %d %q (must not read this computer's file)", code, body)
	}
}
