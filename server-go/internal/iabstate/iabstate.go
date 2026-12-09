// Package iabstate serves the in-app browser routes of electron/server.ts
// that need no browser: GET /api/iab/envs (the environments settings
// hold), GET /api/iab/profiles and POST /api/iab/history
// (electron/tools/chromeProfileImporter.ts: Chromium-family profiles on
// disk and their History database), and GET /api/iab/pip/frame, which the
// headless server always answers with resolve()'s error (no <webview> is
// ever bound there, see iabhost/nohost.go).
package iabstate

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/internal/browserenv"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "iab-state"

// Service holds what the routes read.
type Service struct {
	// Settings is the stored settings object (nil: no row).
	Settings func(ctx context.Context) (*jsonx.Object, error)
	// Home is os.homedir() ("" = $HOME); GOOS is process.platform's OS
	// ("" = runtime.GOOS). Tests set both.
	Home, GOOS string
}

// Register adds the routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/iab/envs", Group, false, s.envs)
	r.Handle(http.MethodGet, "/api/iab/profiles", Group, false, s.profiles)
	r.Handle(http.MethodPost, "/api/iab/history", Group, true, s.history)
	r.Handle(http.MethodGet, "/api/iab/pip/frame", Group, false, s.pipFrame)
}

// bodyless: a GET with a body (express.json may reject it) stays Node's.
func bodyless(r *http.Request) bool {
	if r.ContentLength > 0 {
		return false
	}
	n, _ := io.ReadFull(r.Body, make([]byte, 1))
	return n == 0
}

func (s *Service) envs(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !bodyless(r) || s.Settings == nil {
		return httpx.ErrDefer
	}
	st, err := s.Settings(r.Context())
	if err != nil {
		return httpx.ErrDefer
	}
	envs := browserenv.FromSettings(st)
	if browserenv.AnyLossy(envs) {
		return httpx.ErrDefer
	}
	list := []any{envRow(browserenv.DefaultID, "Default")}
	for _, e := range envs {
		list = append(list, envRow(e.ID, e.Name))
	}
	out := jsonx.NewObject()
	out.Set("environments", list)
	httpx.JSON(w, r, 200, out)
	return nil
}

func envRow(id, name string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("id", id)
	o.Set("name", name)
	return o
}

// pipFrame is iabManager.pipFrame(req.query.workspace || soleWorkspaceId())
// with nothing bound: 200 { success: false, error }.
func (s *Service) pipFrame(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !bodyless(r) {
		return httpx.ErrDefer
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return httpx.ErrDefer // querystring's lenient decoding
	}
	var ws any
	switch vals := q["workspace"]; len(vals) {
	case 0:
	case 1:
		ws = vals[0]
	default:
		a := make([]any, len(vals))
		for i, v := range vals {
			a[i] = v
		}
		ws = a
	}
	out := jsonx.NewObject()
	out.Set("success", false)
	out.Set("error", noBrowser(ws))
	httpx.JSON(w, r, 200, out)
	return nil
}

// noBrowser is IabManager.resolve's error with no target bound.
// NoBrowser is the in-app browser's error for workspace ws (a request's
// value, nil for none) when no browser is bound to it.
func NoBrowser(ws any) string { return noBrowser(ws) }

func noBrowser(ws any) string {
	if jsonx.Truthy(ws) {
		return "No in-app browser bound for workspace " + jsString(ws) + ". Open the Preview panel first."
	}
	return "No in-app browser is open. Open the artifact Preview panel first."
}

// jsString is String(v) (arrays join, null elements empty).
func jsString(v any) string {
	if a, ok := v.([]any); ok {
		parts := make([]string, len(a))
		for i, e := range a {
			if e != nil {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return jsonx.ToString(v)
}
