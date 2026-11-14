package testworkspaceroute

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestRoute(t *testing.T) {
	reg := router.New("")
	Register(reg)
	w, err := routetest.Do(t, reg, "GET", "/api/test-workspace-route", "")
	if err != nil || w.Code != 200 || w.Body.String() != `{"message":"Workspace routes are working"}` {
		t.Fatalf("%v %d %s", err, w.Code, w.Body)
	}
}
