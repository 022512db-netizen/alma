package mcpoauth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the router group of the MCP OAuth routes: the status, revoke
// and HTTP-started sign-in under /api/mcp-servers/:id/oauth, and the
// redirect URI /mcp/oauth/callback. The flows Go starts are Go's; a
// callback whose state Go is not waiting on (a Node-started flow) defers.
const Group = "mcp-oauth"

func Register(r *router.Registry, m *Manager) {
	m.init()
	r.Handle(http.MethodGet, "/api/mcp-servers/:id/oauth/status", Group, false, m.getStatus)
	r.Handle(http.MethodDelete, "/api/mcp-servers/:id/oauth", Group, false, m.deleteOAuth)
	r.Handle(http.MethodPost, "/api/mcp-servers/:id/oauth/start", Group, true, m.start)
	r.Handle(http.MethodGet, "/api/mcp-servers/:id/oauth/flow", Group, false, m.getFlow)
	r.Handle(http.MethodPost, "/api/mcp-servers/:id/oauth/cancel", Group, false, m.postCancel)
	r.Handle(http.MethodGet, "/mcp/oauth/callback", Group, false, m.getCallback)
}

func (m *Manager) getStatus(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if m.DB == nil || m.DB() == nil {
		return httpx.ErrDefer
	}
	st, err := m.status(router.Param(r, "id"))
	if err != nil {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, st)
	return nil
}

func (m *Manager) deleteOAuth(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if m.DB == nil || m.DB() == nil {
		return httpx.ErrDefer
	}
	if err := m.revoke(router.Param(r, "id")); err != nil {
		httpx.JSON(w, r, http.StatusInternalServerError, map[string]any{"error": "Failed to revoke OAuth: " + err.Error()})
		return nil
	}
	o := jsonx.NewObject()
	o.Set("success", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (f *flow) json() *jsonx.Object {
	o := jsonx.NewObject()
	if !f.done {
		o.Set("status", "pending")
		return o
	}
	o.Set("status", "done")
	o.Set("success", f.success)
	if f.hasErr {
		o.Set("error", f.err)
	}
	return o
}

func (m *Manager) start(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if m.DB == nil || m.DB() == nil {
		return httpx.ErrDefer
	}
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	raw, _ := b.Val("serverUrl").(string)
	raw = jsonx.TrimJS(raw)
	if raw == "" {
		o := jsonx.NewObject()
		o.Set("error", "serverUrl is required")
		httpx.JSON(w, r, http.StatusBadRequest, o)
		return nil
	}
	serverURL, ok := parseURL(raw)
	if !ok {
		return httpx.ErrDefer
	}
	id := router.Param(r, "id")
	m.mu.Lock()
	if f := m.flows[id]; f != nil && !f.done && f.authURL != "" && f.server == serverURL.href() && m.pendingFor(id) {
		// Still waiting on the page it handed out (Discord: Kotori0629).
		o := jsonx.NewObject()
		o.Set("status", "redirect")
		o.Set("authUrl", f.authURL)
		m.mu.Unlock()
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	m.mu.Unlock()
	m.cancel(id)
	f := &flow{server: serverURL.href()}
	m.mu.Lock()
	m.flows[id] = f
	m.mu.Unlock()

	answer := make(chan *jsonx.Object, 2)
	release := m.captureSink(id, func(authURL string) {
		m.mu.Lock()
		f.authURL = authURL
		m.mu.Unlock()
		o := jsonx.NewObject()
		o.Set("status", "redirect")
		o.Set("authUrl", authURL)
		answer <- o
	})
	go func() {
		ok, msg := m.startOAuth(context.Background(), id, serverURL, false)
		m.mu.Lock()
		f.done, f.success = true, ok
		if !ok {
			f.err, f.hasErr = msg, true
		}
		o := f.json()
		m.mu.Unlock()
		release()
		answer <- o
	}()
	select {
	case o := <-answer:
		httpx.JSON(w, r, http.StatusOK, o)
	case <-r.Context().Done():
	}
	return nil
}

func (m *Manager) getFlow(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	m.mu.Lock()
	f := m.flows[router.Param(r, "id")]
	var o *jsonx.Object
	if f != nil {
		o = f.json()
	}
	m.mu.Unlock()
	if o == nil {
		o = jsonx.NewObject()
		o.Set("status", "idle")
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (m *Manager) postCancel(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	o := jsonx.NewObject()
	o.Set("success", m.cancel(router.Param(r, "id")))
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// query is Express 5's simple query parser, where Go reads it the same way.
func query(raw string) (url.Values, bool) {
	if strings.Count(raw, "&") >= 999 || strings.Contains(raw, ";") {
		return nil, false
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for k, vs := range v {
		if !utf8.ValidString(k) {
			return nil, false
		}
		for _, s := range vs {
			if !utf8.ValidString(s) {
				return nil, false
			}
		}
	}
	return v, true
}

// qstr is req.query[k] as `typeof … === 'string'` reads it: nil when absent
// or an array.
func qstr(v url.Values, k string) *string {
	if vs := v[k]; len(vs) == 1 {
		return &vs[0]
	}
	return nil
}

func (m *Manager) getCallback(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := query(r.URL.RawQuery)
	if !ok || len(q["error"]) > 1 {
		return httpx.ErrDefer
	}
	state := qstr(q, "state")
	if state == nil || *state == "" {
		sendPage(w, r, http.StatusBadRequest, false, "Missing state parameter")
		return nil
	}
	if !m.isPending(*state) {
		if e, ok := m.endedPage(*state); ok {
			sendPage(w, r, e.status, e.success, e.msg)
			return nil
		}
		if m.NodeIdle != nil && m.NodeIdle() { // G463
			sendPage(w, r, http.StatusBadRequest, false, "Unknown authorization request")
			return nil
		}
		return httpx.DeferBecause("oauth state not Go's")
	}
	code, errp := qstr(q, "code"), qstr(q, "error")
	if !m.callback(*state, code, errp) {
		return httpx.ErrDefer
	}
	if errp != nil && *errp != "" {
		sendPage(w, r, http.StatusOK, false, "Authorization failed: "+*errp)
	} else {
		sendPage(w, r, http.StatusOK, true, "Authorization successful! You can close this window.")
	}
	return nil
}
