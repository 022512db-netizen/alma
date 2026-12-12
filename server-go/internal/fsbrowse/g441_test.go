package fsbrowse

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G441: a folder holding a name outside ASCII is listed in Go while Node
// is idle, and still Node's (with a why) while it runs.
func TestG441LooseWhileIdle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, "pick")
	for _, d := range []string{"文档", "b", "A", "écrit", "x" + "123456789012345678901234567890"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	q := "/api/fs/browse?path=" + url.QueryEscape(dir)
	idle := true
	reg := router.New("")
	RegisterIdle(reg, func() bool { return idle })
	o := routetest.Obj(t, reg, "GET", q, "", 200)
	if got := names(o.Val("entries")); got != "A,b,écrit,x123456789012345678901234567890,文档" {
		t.Fatalf("entries %s", got)
	}
	idle = false
	_, err := routetest.Do(t, reg, "GET", q, "")
	if !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != "folder name outside ascii" {
		t.Fatalf("Node up: %v %q", err, httpx.DeferWhy(err))
	}
	plain := router.New("")
	Register(plain)
	if _, err := routetest.Do(t, plain, "GET", q, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Register: %v", err)
	}
}
