package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A github.com release-download URL resolves to the API asset URL of the
// same name, which is what k2Download switches to when github.com 504s.
func TestK2GithubAPIAsset(t *testing.T) {
	var auth, accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/larksuite/cli/releases/tags/v1.0.52" {
			http.NotFound(w, r)
			return
		}
		auth, accept = r.Header.Get("Authorization"), r.Header.Get("Accept")
		w.Write([]byte(`{"assets":[{"name":"other.zip","url":"X"},{"name":"lark-cli-1.0.52-darwin-arm64.tar.gz","url":"https://api.github.com/repos/larksuite/cli/releases/assets/443813909"}]}`))
	}))
	defer srv.Close()
	old := k2GithubAPIBase
	k2GithubAPIBase = srv.URL
	defer func() { k2GithubAPIBase = old }()
	t.Setenv("ALMA_DL_TOKEN", "tok")

	got, err := k2GithubAPIAsset("https://github.com/larksuite/cli/releases/download/v1.0.52/lark-cli-1.0.52-darwin-arm64.tar.gz")
	if err != nil || got != "https://api.github.com/repos/larksuite/cli/releases/assets/443813909" {
		t.Fatalf("got %q, %v", got, err)
	}
	if auth != "Bearer tok" || accept != "application/vnd.github+json" {
		t.Fatalf("headers: auth=%q accept=%q", auth, accept)
	}
	if got, err := k2GithubAPIAsset("https://registry.npmjs.org/x/-/x-1.tgz"); got != "" || err != nil {
		t.Fatalf("non-GitHub URL: %q, %v", got, err)
	}
	if _, err := k2GithubAPIAsset("https://github.com/larksuite/cli/releases/download/v1.0.52/missing.zip"); err == nil {
		t.Fatal("a missing asset should be an error")
	}
}
