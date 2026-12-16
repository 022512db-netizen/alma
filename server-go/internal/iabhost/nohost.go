package iabhost

import (
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/alma/server-go/internal/browserenv"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The headless Node server never has an Electron <webview> bound (the
// electron shim's webContents.fromId is always null), so with no native host
// connected every iabManager call fails in resolve(). These are those
// answers, op by op, as the route handlers in electron/server.ts give them.

// throwsOps rethrow resolve()'s error: 500 { error }.
var throwsOps = map[string]bool{
	"info": true, "reload": true, "back": true, "forward": true, "screenshot": true,
	"cdp": true, "dom-click": true, "dom-type": true,
}

// failOps catch it: 200 { success: false, error }.
var failOps = map[string]bool{
	"click": true, "type": true, "eval": true, "scroll": true, "read-dom": true, "read": true,
	"viewport": true, "locator": true, "upload": true, "download": true, "download-media": true,
	"export": true, "export-gsuite": true, "get-visible-dom": true,
}

var cuaActions = map[string]bool{"click": true, "double_click": true, "move": true, "scroll": true, "type": true, "keypress": true}

var dialogActions = map[string]bool{"watch": true, "get": true, "accept": true, "dismiss": true}

// noBrowser is IabManager.resolve's error with no target bound.
func noBrowser(ws any) string {
	if jsonx.Truthy(ws) {
		return "No in-app browser bound for workspace " + jsString(ws, true) + ". Open the Preview panel first."
	}
	return "No in-app browser is open. Open the artifact Preview panel first."
}

// noHost answers op with no native host connected; anything else (other
// methods, a body express.json treats differently) stays Node's. navigate
// checks --env first (400), then fails in resolve() like the rest.
func (h *Hub) noHost(op string, w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if op != "status" {
			if r.Method == http.MethodHead {
				return httpx.ErrDefer
			}
			return notFound(w, r, nil, false)
		}
		n, _ := io.ReadFull(r.Body, make([]byte, 1))
		if n > 0 || r.ContentLength > 0 {
			return httpx.ErrDefer
		}
		out := jsonx.NewObject()
		out.Set("targets", []any{})
		httpx.JSON(w, r, 200, out)
		return nil
	}
	if r.Method != http.MethodPost || op == "status" {
		return notFound(w, r, body, over)
	}
	req := jsonx.NewObject()
	if len(body) > 0 || over {
		o, ok := httpx.JSONBody(r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		req = o
	}
	if op == "navigate" {
		return h.navigateNoHost(w, r, req)
	}
	ws := req.Val("workspace")
	fail := func() error {
		out := jsonx.NewObject()
		out.Set("success", false)
		out.Set("error", noBrowser(ws))
		httpx.JSON(w, r, 200, out)
		return nil
	}
	reject := func(status int, msg string) error {
		out := jsonx.NewObject()
		out.Set("error", msg)
		httpx.JSON(w, r, status, out)
		return nil
	}
	switch {
	case throwsOps[op]:
		return reject(500, noBrowser(ws))
	case failOps[op]:
		return fail()
	case op == "cua":
		a, present := req.Get("action")
		if s, ok := a.(string); ok && cuaActions[s] {
			return fail()
		}
		return reject(400, "Unknown cua action: "+jsString(a, present))
	case op == "dialog":
		a, present := req.Get("action")
		s, _ := a.(string)
		if dialogActions[s] {
			return fail()
		}
		if s == "stop" {
			out := jsonx.NewObject()
			out.Set("success", true)
			httpx.JSON(w, r, 200, out)
			return nil
		}
		return reject(400, "Unknown dialog action: "+jsString(a, present))
	case op == "rebuild":
		return notFound(w, r, body, over)
	}
	return httpx.ErrDefer
}

// navigateNoHost is the app.post('/api/iab/{*path}') thread mapping (only
// for req.path === '/api/iab/navigate' exactly) and then the navigate
// route: unknownBrowserEnvError's 400, else resolve()'s 500.
func (h *Hub) navigateNoHost(w http.ResponseWriter, r *http.Request, req *jsonx.Object) error {
	if thread, ok := req.Val("thread").(string); ok {
		ws, err := threadWorkspace(r.Context(), h.cfg.DB, thread)
		if err != nil {
			return httpx.ErrDefer
		}
		if ws != "" && !jsonx.Truthy(req.Val("workspace")) && r.Method == http.MethodPost && rawPath(r.RequestURI) == "/api/iab/navigate" {
			req.Set("workspace", ws)
		}
	}
	if env, ok := req.Val("env").(string); ok {
		if env = jsonx.TrimJS(env); env != "" {
			if h.cfg.Settings == nil {
				return httpx.ErrDefer
			}
			st, err := h.cfg.Settings(r.Context())
			if err != nil {
				return httpx.ErrDefer
			}
			envs := browserenv.FromSettings(st)
			if browserenv.AnyLossy(envs) {
				return httpx.ErrDefer
			}
			if _, found := browserenv.Find(envs, env); !found {
				out := jsonx.NewObject()
				out.Set("error", browserenv.UnknownError(envs, env))
				httpx.JSON(w, r, 400, out)
				return nil
			}
		}
	}
	out := jsonx.NewObject()
	out.Set("error", noBrowser(req.Val("workspace")))
	httpx.JSON(w, r, 500, out)
	return nil
}

// notFound is the /api catch-all's 404 for a method no /api/iab route takes
// for op (GET of anything but status; POST status; PUT, DELETE, PATCH), as
// Node gives it with no host connected (G23). A GET carrying a body, a body
// express.json may read otherwise, or a path Express would read as another
// (case, encoding, a trailing slash) stays Node's.
func notFound(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		return httpx.ErrDefer
	}
	p := rawPath(r.RequestURI)
	op, ok := strings.CutPrefix(p, "/api/iab/")
	if !ok || !slices.Contains(HostOps, op) {
		return httpx.ErrDefer
	}
	if r.Method == http.MethodGet {
		n, _ := io.ReadFull(r.Body, make([]byte, 1))
		if n > 0 || r.ContentLength > 0 {
			return httpx.ErrDefer
		}
	} else if len(body) > 0 || over {
		if _, ok := httpx.JSONBody(r, body, over); !ok {
			return httpx.ErrDefer
		}
	}
	out := jsonx.NewObject()
	out.Set("error", "Route not found")
	out.Set("path", r.RequestURI) // req.originalUrl
	httpx.JSON(w, r, http.StatusNotFound, out)
	return nil
}
