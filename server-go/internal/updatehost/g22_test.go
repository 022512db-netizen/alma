package updatehost

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G22: with no native host and Node idle, status is the headless
// getAppInfo(); G23: check and download are the unsupported updater's
// answers. A supported updater's check and download, install, a Node that
// is up and a Node-owned group still defer.
func TestG22IdleStatus(t *testing.T) {
	idle, known, supported := true, true, false
	s := &Service{Idle: func() (*jsonx.Object, bool) {
		if !idle || !known {
			return nil, false
		}
		return HeadlessAppInfo("0.4.9", supported), true
	}}
	reg := router.New("")
	s.Register(reg)

	w, err := do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"name":"alma","version":"0.4.9","autoUpdateSupported":false,"autoUpdateStatus":{"status":"unsupported","detail":"Auto-update is only available for distribution builds."}}`)
	w, err = do(t, reg, "POST", "/api/update/check", "", local)
	want(t, w, err, 200, `{"status":"unsupported","message":"Auto-update is only available for distribution builds."}`)
	w, err = do(t, reg, "POST", "/api/update/download", "", local)
	want(t, w, err, 200, `{"success":false,"error":"Auto-update is only available for distribution builds."}`)
	if _, err := do(t, reg, "POST", "/api/update/install", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("install: %v", err)
	}
	supported = true
	for _, c := range []struct{ method, path string }{{"POST", "/api/update/check"}, {"POST", "/api/update/download"}} {
		if _, err := do(t, reg, c.method, c.path, "", local); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("supported %s %s: %v", c.method, c.path, err)
		}
	}
	supported = false
	known = false
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("version unknown: %v", err)
	}
	known, idle = true, false
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node up: %v", err)
	}
	idle = true
	s.nodeOwned = true
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node owns the group: %v", err)
	}

	if got := HeadlessAppInfo("1.2.3", true).String(); got != `{"name":"alma","version":"1.2.3","autoUpdateSupported":true,"autoUpdateStatus":{"status":"idle"}}` {
		t.Fatalf("supported: %s", got)
	}
}
