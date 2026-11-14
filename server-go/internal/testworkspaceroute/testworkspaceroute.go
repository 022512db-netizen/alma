// Package testworkspaceroute is the Go port of GET /api/test-workspace-route
// (electron/server.ts), Node's debug probe that the workspace routes are
// mounted: a constant answer.
package testworkspaceroute

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "test-workspace-route"

// Register adds the route.
func Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/test-workspace-route", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		out := jsonx.NewObject()
		out.Set("message", "Workspace routes are working")
		httpx.JSON(w, r, http.StatusOK, out)
		return nil
	})
}
