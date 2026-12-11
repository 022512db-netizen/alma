package ghstatus

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestGitHubStatus(t *testing.T) {
	reg := router.New("")
	Register(reg)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if runtime.GOOS == "windows" {
		// G307: nothing is ever run here; only the not-installed answer
		// and the defers.
		t.Setenv("ALMA_NODE_WIN_GH", "")
		w, err := routetest.Do(t, reg, "GET", "/api/github/status", "")
		if err != nil || w.Body.String() != `{"isInstalled":false,"isAuthenticated":false,"error":"GitHub CLI (gh) is not installed"}` {
			t.Fatalf("windows no gh: %v %s", err, w.Body)
		}
		t.Setenv("PATH", "rel;"+dir)
		if _, err := routetest.Do(t, reg, "GET", "/api/github/status", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("relative entry: want defer, got %v", err)
		}
		t.Setenv("PATH", dir)
		t.Setenv("ALMA_NODE_WIN_GH", "1")
		if _, err := routetest.Do(t, reg, "GET", "/api/github/status", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("kill switch: want defer, got %v", err)
		}
		return
	}
	body := func() string {
		t.Helper()
		w, err := routetest.Do(t, reg, "GET", "/api/github/status", "")
		if err != nil || w.Code != 200 {
			t.Fatalf("%v %d %s", err, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := body(); got != `{"isInstalled":false,"isAuthenticated":false,"error":"GitHub CLI (gh) is not installed"}` {
		t.Fatalf("no gh: %s", got)
	}

	gh := filepath.Join(dir, "gh")
	script := func(s string) {
		t.Helper()
		if err := os.WriteFile(gh, []byte("#!/bin/sh\n"+s+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct{ script, want string }{
		{`[ "$1" = --version ] && { echo gh version 2; exit 0; }
echo "github.com
  ✓ Logged in to github.com account octo-cat (keyring)"`,
			`{"isInstalled":true,"isAuthenticated":true,"username":"octo-cat"}`},
		{`[ "$1" = --version ] && exit 0; echo "logged in somewhere"`,
			`{"isInstalled":true,"isAuthenticated":true}`},
		{`[ "$1" = --version ] && exit 0; echo "You are not logged into any GitHub hosts." >&2; exit 1`,
			`{"isInstalled":true,"isAuthenticated":false,"error":"Not authenticated. Run \"gh auth login\" to authenticate."}`},
		{`echo "broken install" >&2; exit 3`,
			`{"isInstalled":false,"isAuthenticated":false,"error":"broken install\n"}`},
		{`exit 2`,
			`{"isInstalled":false,"isAuthenticated":false,"error":"gh command failed with code 2"}`},
	}
	for _, c := range cases {
		script(c.script)
		if got := body(); got != c.want {
			t.Fatalf("script %q:\n got %s\nwant %s", c.script, got, c.want)
		}
	}

	// Killed by a signal (Node: code null), and a gh Go's lookup skips.
	script(`kill -9 $$`)
	if _, err := routetest.Do(t, reg, "GET", "/api/github/status", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("signal: want defer, got %v", err)
	}
	os.Chmod(gh, 0o644)
	if _, err := routetest.Do(t, reg, "GET", "/api/github/status", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("non-executable gh: want defer, got %v", err)
	}
}
