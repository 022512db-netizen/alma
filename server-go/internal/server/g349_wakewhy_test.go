package server

import (
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// G349: a proxied request's wake reason says why Go deferred it, and the
// wake cleaner keeps the why.
func TestG349ProxyWakeReason(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/activity-recorder/suggestions?lang=zh", nil)
	if got := proxyWakeReason(r); got != "proxy GET /api/activity-recorder/suggestions" {
		t.Fatal(got)
	}
	r = r.WithContext(httpx.WithDeferWhy(r.Context(), "tool model: unported request: system proxy"))
	got := proxyWakeReason(r)
	if got != "proxy GET /api/activity-recorder/suggestions (tool model: unported request: system proxy)" {
		t.Fatal(got)
	}
	if kind, clean := cleanWakeReason(got); kind != "proxy" || clean != got {
		t.Fatal(kind, clean)
	}
	if _, clean := cleanWakeReason("proxy GET /api/activity-recorder/suggestions (tool model: provider type magpie-gw)"); clean != "proxy GET /api/activity-recorder/suggestions (tool model: provider type magpie-gw)" {
		t.Fatal(clean)
	}
}

// G358: a bridge call's wake reason says why the Go side left it to Node,
// and the wake cleaner keeps it.
func TestG358BridgeWakeReason(t *testing.T) {
	call := "nodebridge.(*Client).ThreadsRT <- threadshttp.(*Service).contextUsage"
	if got := bridgeWakeReason(call, ""); got != "bridge "+call {
		t.Fatal(got)
	}
	got := bridgeWakeReason(call, "gauge: no provider row (a plugin or built-in provider)")
	if got != "bridge "+call+" (gauge: no provider row (a plugin or built-in provider))" {
		t.Fatal(got)
	}
	if kind, clean := cleanWakeReason(got); kind != "bridge" || clean != got {
		t.Fatal(kind, clean)
	}
}
