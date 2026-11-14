// Package system is the /api/system routes of electron/server.ts: the font
// list (font-list's getFonts), the installed-apps picker and a website's
// icon (site-icon.ts).
//
// The Go server always runs with the headless Node server
// (electron/headless/server-entry.ts sets ALMA_HEADLESS=1), and these
// routes answer as that server does: installed apps are unsupported there
// (installedAppsSupported() is false), and nativeImage is the headless
// shim, whose images are always empty, so a raster icon never decodes and
// only an SVG icon is found.
package system

import (
	"context"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group name.
const Group = "system"

// Service holds what the routes reach outside the process.
type Service struct {
	// Families lists the font families as font-list's platform getter
	// does; ok=false leaves the request to Node.
	Families func(ctx context.Context) ([]string, bool)
	// Fetch is site-icon.ts fetchLimited.
	Fetch FetchFunc
}

// Register adds the routes, with fetch as site-icon's network.
func Register(r *router.Registry, fetch FetchFunc) {
	(&Service{Families: platformFamilies, Fetch: fetch}).Register(r)
}

// Register adds the group's routes served from s.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/system/fonts", Group, false, s.fonts)
	r.Handle(http.MethodGet, "/api/system/installed-apps", Group, false, installedApps)
	r.Handle(http.MethodGet, "/api/system/installed-apps/icon", Group, false, installedAppIcon)
	r.Handle(http.MethodGet, "/api/system/site-icon", Group, false, s.siteIcon)
}

// installedApps is GET /api/system/installed-apps on the headless server:
// { supported: false, apps: [] }.
func installedApps(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	out := jsonx.NewObject()
	out.Set("supported", false)
	out.Set("apps", []any{})
	httpx.JSON(w, r, 200, out)
	return nil
}

// installedAppIcon is GET /api/system/installed-apps/icon on the headless
// server: installedAppIcon() is null for every path, so an empty 404.
func installedAppIcon(w http.ResponseWriter, _ *http.Request, _ []byte, _ bool) error {
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Length", "0")
	w.WriteHeader(http.StatusNotFound)
	return nil
}
