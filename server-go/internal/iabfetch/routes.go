package iabfetch

import (
	"context"
	"net/http"

	"github.com/yetone/alma/server-go/internal/browserenv"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Routes serves POST /api/iab/fetch and POST /api/iab/clipboard. Neither
// is a host op, so the app.all forwarding passes them on, and the
// app.post middleware sets body.workspace from body.thread only for a
// live Electron target, which the headless server never has.
type Routes struct {
	// Host is the native app's in-app browser host; nil for none.
	Host Host
	// Settings is the stored settings (the browser environments).
	Settings func(ctx context.Context) (*jsonx.Object, error)
	// HTTP fetches one URL over HTTP (OverHTTP with the server's deps).
	HTTP HTTPFunc
}

// Register adds the two routes under group.
func (rt *Routes) Register(r *router.Registry, group string) {
	r.Handle(http.MethodPost, "/api/iab/clipboard", group, true, rt.clipboard)
	r.Handle(http.MethodPost, "/api/iab/fetch", group, true, rt.fetch)
}

// body is req.body || {}: an empty body reads as none; one express.json
// might read otherwise stays Node's.
func body(r *http.Request, b []byte, over bool) (*jsonx.Object, bool) {
	if len(b) == 0 && !over {
		return jsonx.NewObject(), true
	}
	return httpx.JSONBody(r, b, over)
}

// clipboard is the clipboard route over the headless shim, whose clipboard
// reads empty and takes writes without keeping them.
func (rt *Routes) clipboard(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	req, ok := body(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("success", true)
	if a, _ := req.Val("action").(string); a == "write" {
		// Buffer.from(<non-string>, 'base64') throws: Node's own answer.
		if img := req.Val("imageBase64"); jsonx.Truthy(img) {
			if _, isStr := img.(string); !isStr {
				return httpx.ErrDefer
			}
		}
	} else {
		v := jsonx.NewObject()
		v.Set("text", "")
		v.Set("hasImage", false)
		out.Set("value", v)
	}
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// fetch is the fetch route: unknownBrowserEnvError's 400, then
// fetchUrlsHeadless.
func (rt *Routes) fetch(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	req, ok := body(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	var urls []any
	if arr, isArr := req.Val("urls").([]any); isArr {
		urls = arr
	} else if u := req.Val("url"); jsonx.Truthy(u) {
		urls = []any{u}
	}
	env := ""
	if e, isStr := req.Val("env").(string); isStr {
		env = jsonx.TrimJS(e)
	}
	if env != "" {
		if rt.Settings == nil {
			return httpx.ErrDefer
		}
		st, err := rt.Settings(r.Context())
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
			httpx.JSON(w, r, http.StatusBadRequest, out)
			return nil
		}
	}
	o := Options{
		HTML:        jsonx.Truthy(req.Val("html")),
		WaitMs:      req.Val("waitMs"),
		TimeoutMs:   req.Val("timeoutMs"),
		Env:         env,
		WorkspaceID: req.Val("workspace"),
	}
	value, err := Headless(r.Context(), urls, o, rt.Host, rt.HTTP)
	if err != nil {
		if r.Context().Err() != nil {
			return nil // the client hung up: nothing to answer
		}
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("success", true)
	out.Set("value", value)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}
