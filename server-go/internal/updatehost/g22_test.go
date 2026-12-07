package updatehost

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G22/G23: with no native host and Node idle, the four routes are
// server.ts's fixed fallback (no self-updater). A Node that is up, a
// self-updater or an unknown version (Idle's ok=false) and a Node-owned
// group still defer.
func TestG22IdleStatus(t *testing.T) {
	idle := true
	s := &Service{Idle: func() (*jsonx.Object, bool) {
		if !idle {
			return nil, false
		}
		return HeadlessAppInfo("0.4.9", "darwin", "arm64"), true
	}}
	reg := router.New("")
	s.Register(reg)

	w, err := do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"name":"Alma","version":"0.4.9","platform":"darwin","arch":"arm64","status":"idle","autoDownload":false}`)
	w, err = do(t, reg, "POST", "/api/update/check", "", local)
	want(t, w, err, 200, `{"status":"unavailable","message":"Native updater host not connected"}`)
	w, err = do(t, reg, "POST", "/api/update/download", "", local)
	want(t, w, err, 200, `{"success":false,"error":"Native updater host not connected"}`)
	w, err = do(t, reg, "POST", "/api/update/install", "", local)
	want(t, w, err, 200, `{"status":"declined"}`)
	idle = false
	for _, c := range []struct{ method, path string }{{"GET", "/api/update/status"}, {"POST", "/api/update/check"}, {"POST", "/api/update/install"}} {
		if _, err := do(t, reg, c.method, c.path, "", local); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("Node up %s %s: %v", c.method, c.path, err)
		}
	}
	idle = true
	s.nodeOwned = true
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node owns the group: %v", err)
	}
	for _, c := range []struct{ goos, goarch, want string }{
		{"windows", "amd64", `"platform":"win32","arch":"x64"`},
		{"linux", "386", `"platform":"linux","arch":"ia32"`},
	} {
		if got := HeadlessAppInfo("1.2.3", c.goos, c.goarch).String(); !strings.Contains(got, c.want) {
			t.Fatalf("%s/%s: %s", c.goos, c.goarch, got)
		}
	}
}
