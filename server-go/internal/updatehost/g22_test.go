package updatehost

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G22: with no native host and Node idle, status is the headless
// getAppInfo(); the other ops, a Node that is up and a Node-owned group
// still defer.
func TestG22IdleStatus(t *testing.T) {
	idle, known := true, true
	s := &Service{Idle: func() (*jsonx.Object, bool) {
		if !idle || !known {
			return nil, false
		}
		return HeadlessAppInfo("0.4.9", false), true
	}}
	reg := router.New("")
	s.Register(reg)

	w, err := do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"name":"alma","version":"0.4.9","autoUpdateSupported":false,"autoUpdateStatus":{"status":"unsupported","detail":"Auto-update is only available for distribution builds."}}`)
	for _, c := range []struct{ method, path string }{{"POST", "/api/update/check"}, {"POST", "/api/update/download"}} {
		if _, err := do(t, reg, c.method, c.path, "", local); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s %s: %v", c.method, c.path, err)
		}
	}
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
