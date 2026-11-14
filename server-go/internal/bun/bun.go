// Package bun is the Go port of the /api/bun routes (getBunStatus,
// installBun, executeBunCode, getBunExecution and cancelBunExecution in
// electron/server.ts) and of the /ws/bun/<id> output socket (B33).
//
// Install is a no-op: Bun ships with the app. Status asks Node's
// resolveBunPath through the bridge (it reads Electron's resourcesPath and
// appPath). Executions started here run in Go (Sandbox); the in-process
// PTC tool keeps its own executions in Node's bunSandbox, so a GET, DELETE
// or socket for an id Go did not start goes to Node.
package bun

import (
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "bun"

// WSPrefix is the execution output socket's path prefix.
const WSPrefix = "/ws/bun/"

// Register adds the routes, in Express's order.
func Register(r *router.Registry, s *Sandbox) {
	r.Handle(http.MethodGet, "/api/bun/status", Group, false, s.status)
	r.Handle(http.MethodPost, "/api/bun/install", Group, true, install)
	r.Handle(http.MethodPost, "/api/bun/execute", Group, true, s.executeRoute)
	r.Handle(http.MethodGet, "/api/bun/executions/:id", Group, false, s.getExecution)
	r.Handle(http.MethodDelete, "/api/bun/executions/:id", Group, false, s.cancelRoute)
}

func install(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if len(body) > 0 || over {
		// express.json answers a malformed body itself (400).
		if _, ok := httpx.JSONBody(r, body, over); !ok {
			return httpx.ErrDefer
		}
	}
	out := jsonx.NewObject()
	out.Set("success", true)
	out.Set("message", "Bun is bundled with the application")
	httpx.JSON(w, r, 200, out)
	return nil
}

func (s *Sandbox) status(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	p, err := s.BunPath(r.Context())
	if err != nil {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("installed", p != "")
	if p != "" {
		out.Set("path", p)
	}
	httpx.JSON(w, r, 200, out)
	return nil
}

func hasSurrogateEscape(body []byte) bool {
	s := strings.ToLower(string(body))
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func (s *Sandbox) executeRoute(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	// No body leaves req.body undefined, and destructuring it throws (a 500
	// from Node); a lone surrogate or a byte that is not UTF-8 would reach
	// the script file differently.
	if len(body) == 0 || over || hasSurrogateEscape(body) || !utf8.Valid(body) {
		return httpx.ErrDefer
	}
	o, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	code, isStr := o.Val("code").(string)
	if !isStr || code == "" {
		httpx.Error(w, r, 400, "Code is required")
		return nil
	}
	lang := "typescript"
	if l, _ := o.Val("language").(string); l == "javascript" {
		lang = l
	}
	timeout := float64(30000)
	if t, isNum := o.Val("timeout").(float64); isNum {
		if math.IsInf(t, 0) || math.IsNaN(t) {
			return httpx.ErrDefer
		}
		timeout = t
	}
	id, err := s.execute(r.Context(), code, lang, timeout)
	switch err {
	case nil:
	case errNoBun:
		httpx.Error(w, r, 500, err.Error())
		return nil
	default:
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("executionId", id)
	httpx.JSON(w, r, 200, out)
	return nil
}

func (s *Sandbox) getExecution(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	sess := s.session(router.Param(r, "id"))
	if sess == nil {
		return httpx.ErrDefer // Node's, or unknown: Node answers the 404
	}
	httpx.JSON(w, r, 200, sess)
	return nil
}

func (s *Sandbox) cancelRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	found, ok := s.cancel(router.Param(r, "id"))
	switch {
	case ok:
		out := jsonx.NewObject()
		out.Set("cancelled", true)
		httpx.JSON(w, r, 200, out)
	case found:
		httpx.Error(w, r, 404, "Execution not found or already completed")
	default:
		return httpx.ErrDefer
	}
	return nil
}
