package providers

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestPluginRoutesNotPlugin(t *testing.T) {
	reg := router.New("")
	(&Service{}).registerPluginRoutes(reg)
	routes := [][2]string{
		{"POST", "/authenticate"}, {"POST", "/logout"}, {"GET", "/accounts"},
		{"DELETE", "/accounts/a%201"}, {"POST", "/refresh-quotas"},
	}
	for _, rt := range routes {
		for _, id := range []string{"custom-1", "Plugin:x", "%20plugin:x", "openai"} {
			w, err := routetest.Do(t, reg, rt[0], "/api/providers/"+id+rt[1], "")
			if err != nil || w.Code != 400 || w.Body.String() != `{"error":"Not a plugin provider"}` {
				t.Errorf("%s %s %s: %v %d %s", rt[0], id, rt[1], err, w.Code, w.Body)
			}
		}
		for _, id := range []string{"plugin:x", "plugin%3Ax", "plugin:"} {
			if _, err := routetest.Do(t, reg, rt[0], "/api/providers/"+id+rt[1], ""); !errors.Is(err, httpx.ErrDefer) {
				t.Errorf("%s %s %s: %v, want defer", rt[0], id, rt[1], err)
			}
		}
		// A body is express.json's first.
		if _, err := routetest.Do(t, reg, rt[0], "/api/providers/custom-1"+rt[1], "{"); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s with a body: %v, want defer", rt[0], err)
		}
	}
}

func TestPluginRoutesKillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_PROVIDER_PLUGIN_ROUTES", "1")
	reg := router.New("")
	(&Service{}).registerPluginRoutes(reg)
	if reg.Lookup(httptest.NewRequest("GET", "/api/providers/x/accounts", nil)) != nil {
		t.Fatal("kill switch: route still registered")
	}
}
