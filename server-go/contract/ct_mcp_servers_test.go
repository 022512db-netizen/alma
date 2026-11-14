//go:build contract

package contract

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

var mcpServerShape = obj{
	"id": "string", "name": "string", "config": "object", "enabled": true,
	"status": "string", "installedAt": "string", "updatedAt": "string",
}

func ctMCPServerByID(c *ctClient, id string) map[string]any {
	for _, s := range c.get("/api/mcp-servers").Want(200).Arr() {
		if m, _ := s.(map[string]any); m != nil && m["id"] == id {
			return m
		}
	}
	return nil
}

func TestCtMCPServersCRUD(t *testing.T) {
	c := newClient(t)
	node, script := ctMCPScript(t)
	name := uniq("ct-mcp")
	t.Cleanup(func() { ctMCPRemove(t, c, name) })

	// route: GET /api/mcp-servers
	list := c.get("/api/mcp-servers").Want(200).Arr()
	assertShape(t, "GET /api/mcp-servers", list, arr{mcpServerShape})

	// route: POST /api/mcp-servers
	created := c.post("/api/mcp-servers", map[string]any{
		"name": name, "config": map[string]any{"command": node, "args": []string{script, name}, "extra": "kept"},
	}).Want(201).Obj()
	assertShape(t, "POST /api/mcp-servers", created, mcpServerShape)
	if created["id"] != name || created["name"] != name || created["status"] != "connecting" {
		t.Fatalf("created: %v", created)
	}
	// The response echoes the request's config as sent.
	if dig(created, "config", "extra") != "kept" || dig(created, "config", "command") != node {
		t.Fatalf("created config: %v", created["config"])
	}

	// Validation.
	for _, bad := range []map[string]any{
		{},
		{"name": name + "-x"},
		{"config": map[string]any{"command": node}},
		{"name": name + "-x", "config": map[string]any{"args": []string{"a"}}},
	} {
		r := c.post("/api/mcp-servers", bad).Want(400).Obj()
		if !strings.Contains(str(r["error"]), "Missing required fields") {
			t.Fatalf("POST %v: %v", bad, r)
		}
	}
	if r := c.post("/api/mcp-servers", map[string]any{"name": name, "config": map[string]any{"command": node}}).Want(409).Obj(); r["error"] != "MCP server with this name already exists" {
		t.Fatalf("duplicate: %v", r)
	}

	// route: GET /api/mcp-servers/:id
	got := c.get("/api/mcp-servers/" + esc(name)).Want(200).Obj()
	assertShape(t, "GET /api/mcp-servers/:id", got, mcpServerShape)
	// Only command/args/env are stored for a stdio server.
	if dig(got, "config", "command") != node || dig(got, "config", "extra") != nil {
		t.Fatalf("stored config: %v", got["config"])
	}
	if a, _ := dig(got, "config", "args").([]any); len(a) != 2 || a[0] != script {
		t.Fatalf("stored args: %v", got["config"])
	}
	ctMCPWaitConnected(t, c, name)
	eventually(t, 10*time.Second, "status connected", func() bool {
		return c.get("/api/mcp-servers/"+esc(name)).Want(200).Obj()["status"] == "connected"
	})
	if s := ctMCPServerByID(c, name); s == nil || s["status"] != "connected" || s["name"] != name {
		t.Fatalf("list entry: %v", s)
	}
	if r := c.get("/api/mcp-servers/" + esc(uniq("ct-missing"))).Want(404).Obj(); r["error"] != "MCP server not found" {
		t.Fatalf("GET missing: %v", r)
	}

	// route: PUT /api/mcp-servers/:id
	upd := c.put("/api/mcp-servers/"+esc(name), map[string]any{
		"config": map[string]any{"env": map[string]any{"CT_FLAG": "1"}},
	}).Want(200).Obj()
	assertShape(t, "PUT /api/mcp-servers/:id", upd, mcpServerShape)
	// A partial config keeps the other fields.
	if upd["status"] != "connecting" || dig(upd, "config", "command") != node || dig(upd, "config", "env", "CT_FLAG") != "1" {
		t.Fatalf("PUT partial config: %v", upd)
	}
	if a, _ := dig(upd, "config", "args").([]any); len(a) != 2 {
		t.Fatalf("PUT lost args: %v", upd["config"])
	}
	if r := c.put("/api/mcp-servers/"+esc(uniq("ct-missing")), map[string]any{"config": map[string]any{"command": "x"}}).Want(404).Obj(); r["error"] != "MCP server not found" {
		t.Fatalf("PUT missing: %v", r)
	}

	// Rename moves the config to the new name.
	renamed := uniq("ct-mcp")
	t.Cleanup(func() { ctMCPRemove(t, c, renamed) })
	rn := c.put("/api/mcp-servers/"+esc(name), map[string]any{"name": renamed}).Want(200).Obj()
	if rn["id"] != renamed || rn["name"] != renamed || dig(rn, "config", "env", "CT_FLAG") != "1" {
		t.Fatalf("rename: %v", rn)
	}
	c.get("/api/mcp-servers/" + esc(name)).Want(404)
	c.get("/api/mcp-servers/" + esc(renamed)).Want(200)

	// route: DELETE /api/mcp-servers/:id
	r := c.del("/api/mcp-servers/" + esc(renamed)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("DELETE body: %q", r.Body)
	}
	c.get("/api/mcp-servers/" + esc(renamed)).Want(404)
	if r := c.del("/api/mcp-servers/" + esc(renamed)).Want(404).Obj(); r["error"] != "MCP server not found" {
		t.Fatalf("DELETE missing: %v", r)
	}
	if ctMCPServerByID(c, renamed) != nil {
		t.Fatalf("deleted server still listed")
	}
	eventually(t, 20*time.Second, "client drops the deleted server", func() bool { return ctMCPStatus(c, renamed) == nil })
}

// A remote (url) server that cannot be reached is listed as disconnected
// with the connection error.
func TestCtMCPServersRemoteUnreachable(t *testing.T) {
	c := newClient(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	t.Cleanup(srv.Close)
	name := uniq("ct-mcp-remote")
	t.Cleanup(func() { ctMCPRemove(t, c, name) })

	// route: POST /api/mcp-servers
	created := c.post("/api/mcp-servers", map[string]any{
		"name": name, "config": map[string]any{"url": srv.URL + "/mcp", "headers": map[string]any{"X-Ct": "1"}},
	}).Want(201).Obj()
	if created["status"] != "connecting" || dig(created, "config", "url") != srv.URL+"/mcp" {
		t.Fatalf("created: %v", created)
	}
	// route: GET /api/mcp-servers/:id
	got := c.get("/api/mcp-servers/" + esc(name)).Want(200).Obj()
	if dig(got, "config", "url") != srv.URL+"/mcp" || dig(got, "config", "headers", "X-Ct") != "1" || dig(got, "config", "command") != nil {
		t.Fatalf("stored remote config: %v", got["config"])
	}
	// route: GET /api/mcp-servers
	eventually(t, 40*time.Second, "remote server reports its error", func() bool {
		s := ctMCPServerByID(c, name)
		return s != nil && s["status"] == "disconnected" && str(s["lastError"]) != ""
	})
	st := ctMCPStatus(c, name)
	if st == nil || st["initialized"] != false || str(st["lastError"]) == "" {
		t.Fatalf("client status: %v", st)
	}

	// PUT with a url keeps headers unless given; a remote stays remote.
	// route: PUT /api/mcp-servers/:id
	upd := c.put("/api/mcp-servers/"+esc(name), map[string]any{"config": map[string]any{"url": srv.URL + "/other"}}).Want(200).Obj()
	if dig(upd, "config", "url") != srv.URL+"/other" || dig(upd, "config", "headers", "X-Ct") != "1" {
		t.Fatalf("PUT remote: %v", upd["config"])
	}
	upd = c.put("/api/mcp-servers/"+esc(name), map[string]any{"config": map[string]any{"command": "ignored"}}).Want(200).Obj()
	if dig(upd, "config", "command") != nil || dig(upd, "config", "url") != srv.URL+"/other" {
		t.Fatalf("PUT command onto remote: %v", upd["config"])
	}
	// route: DELETE /api/mcp-servers/:id
	c.del("/api/mcp-servers/" + esc(name)).Want(204)
}

// ctOAuthServer is a minimal OAuth 2.1 authorization server: metadata
// discovery and dynamic client registration; the flow stops at the
// authorization redirect, which the test never follows.
func ctOAuthServer(t *testing.T) *httptest.Server {
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/.well-known/oauth-authorization-server"), strings.HasPrefix(r.URL.Path, "/.well-known/openid-configuration"):
			json.NewEncoder(w).Encode(map[string]any{
				"issuer":                           base,
				"authorization_endpoint":           base + "/authorize",
				"token_endpoint":                   base + "/token",
				"registration_endpoint":            base + "/register",
				"response_types_supported":         []string{"code"},
				"grant_types_supported":            []string{"authorization_code", "refresh_token"},
				"code_challenge_methods_supported": []string{"S256"},
			})
		case r.URL.Path == "/register" && r.Method == http.MethodPost:
			var meta map[string]any
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &meta)
			if meta == nil {
				meta = map[string]any{}
			}
			meta["client_id"] = "ct-client"
			meta["client_id_issued_at"] = time.Now().Unix()
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(meta)
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	base = srv.URL
	t.Cleanup(srv.Close)
	return srv
}

func TestCtMCPServersOAuthFlow(t *testing.T) {
	c := newClient(t)
	id := uniq("ct-mcp-oauth")
	t.Cleanup(func() { c.del("/api/mcp-servers/" + esc(id) + "/oauth") })
	p := "/api/mcp-servers/" + esc(id)

	// No token, no flow.
	// route: GET /api/mcp-servers/:id/oauth/status
	st := c.get(p + "/oauth/status").Want(200).Obj()
	if st["isAuthorized"] != false || st["needsReauth"] != false || st["error"] != nil {
		t.Fatalf("initial oauth status: %v", st)
	}
	// route: GET /api/mcp-servers/:id/oauth/flow
	if f := c.get(p + "/oauth/flow").Want(200).Obj(); f["status"] != "idle" || len(f) != 1 {
		t.Fatalf("idle flow: %v", f)
	}
	// route: POST /api/mcp-servers/:id/oauth/cancel
	if r := c.post(p+"/oauth/cancel", nil).Want(200).Obj(); r["success"] != false {
		t.Fatalf("cancel with nothing pending: %v", r)
	}
	// route: POST /api/mcp-servers/:id/oauth/start
	for _, body := range []any{nil, map[string]any{}, map[string]any{"serverUrl": "  "}, map[string]any{"serverUrl": 5}} {
		if r := c.post(p+"/oauth/start", body).Want(400).Obj(); r["error"] != "serverUrl is required" {
			t.Fatalf("start %v: %v", body, r)
		}
	}

	// A real flow against a local authorization server stops at the redirect.
	as := ctOAuthServer(t)
	r := c.post(p+"/oauth/start", map[string]any{"serverUrl": as.URL + "/mcp"}).Want(200).Obj()
	if r["status"] != "redirect" {
		t.Fatalf("start: %v", r)
	}
	au, err := url.Parse(str(r["authUrl"]))
	if err != nil || !strings.HasPrefix(str(r["authUrl"]), as.URL+"/authorize") {
		t.Fatalf("authUrl: %v", r["authUrl"])
	}
	q := au.Query()
	if q.Get("client_id") != "ct-client" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		q.Get("state") == "" || q.Get("code_challenge") == "" || !strings.Contains(q.Get("redirect_uri"), "/mcp/oauth/callback") {
		t.Fatalf("authUrl query: %v", q)
	}
	if f := c.get(p + "/oauth/flow").Want(200).Obj(); f["status"] != "pending" {
		t.Fatalf("flow after redirect: %v", f)
	}

	// Cancelling settles the flow with the cancellation error, which the
	// status then reports.
	if r := c.post(p+"/oauth/cancel", nil).Want(200).Obj(); r["success"] != true {
		t.Fatalf("cancel pending: %v", r)
	}
	var flow map[string]any
	eventually(t, 10*time.Second, "flow done", func() bool {
		flow = c.get(p + "/oauth/flow").Want(200).Obj()
		return flow["status"] == "done"
	})
	if flow["success"] != false || flow["error"] != "Authorization cancelled" {
		t.Fatalf("cancelled flow: %v", flow)
	}
	st = c.get(p + "/oauth/status").Want(200).Obj()
	assertShape(t, "oauth status", st, obj{"isAuthorized": false, "needsReauth": true, "error": "Authorization cancelled"})

	// route: DELETE /api/mcp-servers/:id/oauth
	if r := c.del(p + "/oauth").Want(200).Obj(); r["success"] != true {
		t.Fatalf("revoke: %v", r)
	}
	st = c.get(p + "/oauth/status").Want(200).Obj()
	if st["isAuthorized"] != false || st["needsReauth"] != false || st["error"] != nil {
		t.Fatalf("status after revoke: %v", st)
	}
	// Revoking again is fine.
	c.del(p + "/oauth").Want(200)
}

// A server with no OAuth endpoints finishes the flow without a redirect.
func TestCtMCPServersOAuthFlowFails(t *testing.T) {
	c := newClient(t)
	id := uniq("ct-mcp-oauth")
	t.Cleanup(func() { c.del("/api/mcp-servers/" + esc(id) + "/oauth") })
	p := "/api/mcp-servers/" + esc(id)
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	t.Cleanup(dead.Close)

	// route: POST /api/mcp-servers/:id/oauth/start
	r := c.post(p+"/oauth/start", map[string]any{"serverUrl": dead.URL + "/mcp"}).Want(200).Obj()
	if r["status"] != "done" || r["success"] != false || str(r["error"]) == "" {
		t.Fatalf("start against a server without OAuth: %v", r)
	}
	// route: GET /api/mcp-servers/:id/oauth/flow
	f := c.get(p + "/oauth/flow").Want(200).Obj()
	if f["status"] != "done" || f["success"] != false || f["error"] != r["error"] {
		t.Fatalf("flow: %v", f)
	}
	// route: GET /api/mcp-servers/:id/oauth/status
	// NODE-BUG: recordError is an UPDATE of the server's token row, and a
	// flow that fails before client registration never created one, so the
	// failure is lost: status stays clean instead of carrying the error.
	st := c.get(p + "/oauth/status").Want(200).Obj()
	assertShape(t, "status after failed start", st, obj{"isAuthorized": false, "needsReauth": false})
	if st["error"] != nil {
		t.Fatalf("status error %v (Node drops it; update this test if fixed)", st["error"])
	}
	// route: DELETE /api/mcp-servers/:id/oauth
	c.del(p + "/oauth").Want(200)
}
