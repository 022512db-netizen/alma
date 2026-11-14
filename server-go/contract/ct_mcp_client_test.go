//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// encodeURIComponent of the test server's resource URIs.
const (
	ctMCPHelloURI = "ct://doc/hello"
	ctMCPHelloEnc = "ct%3A%2F%2Fdoc%2Fhello"
	ctMCPBlobURI  = "ct://doc/blob"
)

func findBy(list []any, key, val string) map[string]any {
	for _, e := range list {
		if m, _ := e.(map[string]any); m != nil && m[key] == val {
			return m
		}
	}
	return nil
}

func TestCtMCPClientLive(t *testing.T) {
	c := newClient(t)
	name := ctMCPServer(t, c)

	// route: GET /api/mcp-client/status
	status := c.get("/api/mcp-client/status").Want(200).Obj()
	assertShape(t, "status", status, obj{"servers": arr{obj{
		"name": "string", "initialized": "bool", "toolCount": "number", "resourceCount": "number", "lastError?": "string",
	}}})
	st := findBy(status["servers"].([]any), "name", name)
	if st == nil || st["initialized"] != true || st["toolCount"] != 2.0 || st["resourceCount"] != 2.0 {
		t.Fatalf("status entry: %v", st)
	}

	// route: GET /api/mcp-client/tools
	tools := c.get("/api/mcp-client/tools").Want(200).Obj()
	assertShape(t, "tools", tools, obj{"tools": arr{obj{"id": "string", "serverName": "string", "name": "string", "description?": "string", "inputSchema": "object"}}})
	echo := findBy(tools["tools"].([]any), "id", name+"__echo")
	if echo == nil || echo["serverName"] != name || echo["name"] != "echo" || !strings.Contains(str(echo["description"]), name) {
		t.Fatalf("echo tool: %v (tools %v)", echo, tools["tools"])
	}
	if dig(echo, "inputSchema", "properties", "text", "type") != "string" {
		t.Fatalf("echo inputSchema: %v", echo["inputSchema"])
	}

	// route: GET /api/mcp-client/resources
	res := c.get("/api/mcp-client/resources").Want(200).Obj()
	assertShape(t, "resources", res, obj{"resources": arr{obj{"id": "string", "serverName": "string", "uri": "string", "name": "string"}}})
	hello := findBy(res["resources"].([]any), "id", name+"__"+ctMCPHelloEnc)
	assertShape(t, "hello resource", hello, obj{
		"serverName": name, "uri": ctMCPHelloURI, "name": name + "-hello", "title": "Hello",
		"description": "A text resource", "mimeType": "text/plain",
	})

	// route: GET /api/mcp-client/resources/:serverName
	own := c.get("/api/mcp-client/resources/" + esc(name)).Want(200).Obj()
	ownList, _ := own["resources"].([]any)
	if len(ownList) != 2 {
		t.Fatalf("server resources: %v", own)
	}
	// The per-server list is the raw MCP resource (no id/serverName).
	h := findBy(ownList, "uri", ctMCPHelloURI)
	if h == nil || h["id"] != nil || h["serverName"] != nil || h["name"] != name+"-hello" {
		t.Fatalf("raw resource: %v", h)
	}
	if r := c.get("/api/mcp-client/resources/" + esc(uniq("ct-none"))).Want(200).Obj(); len(r["resources"].([]any)) != 0 {
		t.Fatalf("unknown server resources: %v", r)
	}

	// route: GET /api/mcp-client/resource-templates
	tpl := c.get("/api/mcp-client/resource-templates").Want(200).Obj()
	assertShape(t, "templates", tpl, obj{"templates": arr{obj{"id": "string", "serverName": "string", "uriTemplate": "string", "name": "string"}}})
	tp := findBy(tpl["templates"].([]any), "serverName", name)
	assertShape(t, "template", tp, obj{
		"id": name + "__ct%3A%2F%2Fdoc%2F%7Bname%7D", "uriTemplate": "ct://doc/{name}", "name": name + "-doc",
		"description": "Any doc", "mimeType": "text/plain",
	})
}

func TestCtMCPClientReadResource(t *testing.T) {
	c := newClient(t)
	name := ctMCPServer(t, c)

	// route: POST /api/mcp-client/resources/read
	for _, bad := range []map[string]any{{}, {"serverName": name}, {"uri": ctMCPHelloURI}} {
		if r := c.post("/api/mcp-client/resources/read", bad).Want(400).Obj(); r["error"] != "serverName and uri are required" {
			t.Fatalf("read %v: %v", bad, r)
		}
	}
	r := c.post("/api/mcp-client/resources/read", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200).Obj()
	assertShape(t, "read text", r, obj{"content": obj{"uri": ctMCPHelloURI, "mimeType": "text/plain", "text": "hello from " + name}})
	r = c.post("/api/mcp-client/resources/read", map[string]any{"serverName": name, "uri": ctMCPBlobURI}).Want(200).Obj()
	assertShape(t, "read blob", r, obj{"content": obj{"uri": ctMCPBlobURI, "mimeType": "application/octet-stream", "blob": "Y3QtYmxvYg=="}})
	if dig(r, "content", "text") != nil {
		t.Fatalf("blob content has text: %v", r)
	}

	// Errors surface as 500 with the message.
	r = c.post("/api/mcp-client/resources/read", map[string]any{"serverName": name, "uri": "ct://doc/empty"}).Want(500).Obj()
	if r["error"] != "Resource not found: ct://doc/empty" {
		t.Fatalf("empty contents: %v", r)
	}
	r = c.post("/api/mcp-client/resources/read", map[string]any{"serverName": name, "uri": "ct://doc/missing"}).Want(500).Obj()
	if !strings.Contains(str(r["error"]), "ct://doc/missing") {
		t.Fatalf("server error: %v", r)
	}
	missing := uniq("ct-none")
	r = c.post("/api/mcp-client/resources/read", map[string]any{"serverName": missing, "uri": ctMCPHelloURI}).Want(500).Obj()
	if r["error"] != "MCP server not available: "+missing {
		t.Fatalf("unknown server: %v", r)
	}
}

func TestCtMCPClientSubscribeWS(t *testing.T) {
	c := newClient(t)
	name := ctMCPServer(t, c)
	// route: WS /ws/mcp-resources
	ws := wsDial(t, "/ws/mcp-resources")

	// route: POST /api/mcp-client/resources/subscribe
	for _, bad := range []map[string]any{{}, {"serverName": name}} {
		if r := c.post("/api/mcp-client/resources/subscribe", bad).Want(400).Obj(); r["error"] != "serverName and uri are required" {
			t.Fatalf("subscribe %v: %v", bad, r)
		}
	}
	missing := uniq("ct-none")
	if r := c.post("/api/mcp-client/resources/subscribe", map[string]any{"serverName": missing, "uri": ctMCPHelloURI}).Want(500).Obj(); r["error"] != "MCP server not available: "+missing {
		t.Fatalf("subscribe unknown server: %v", r)
	}

	// The test server sends notifications/resources/updated right after a
	// subscribe; Alma relays it on /ws/mcp-resources.
	mark := ws.mark()
	if r := c.post("/api/mcp-client/resources/subscribe", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200).Obj(); r["success"] != true || len(r) != 1 {
		t.Fatalf("subscribe: %v", r)
	}
	m := ws.waitFor(mark, 10*time.Second, "resource_updated", func(m map[string]any) bool {
		return m["type"] == "resource_updated" && dig(m, "data", "serverName") == name
	})
	assertShape(t, "resource_updated", m, obj{"type": "resource_updated", "data": obj{"serverName": name, "uri": ctMCPHelloURI}, "timestamp": "string"})

	// route: DELETE /api/mcp-client/resources/subscribe
	if r := c.delBody("/api/mcp-client/resources/subscribe", map[string]any{"uri": ctMCPHelloURI}).Want(400).Obj(); r["error"] != "serverName and uri are required" {
		t.Fatalf("unsubscribe bad: %v", r)
	}
	if r := c.delBody("/api/mcp-client/resources/subscribe", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200).Obj(); r["success"] != true {
		t.Fatalf("unsubscribe: %v", r)
	}
	// Unsubscribing from an unknown server (or twice) is a silent success.
	c.delBody("/api/mcp-client/resources/subscribe", map[string]any{"serverName": name, "uri": ctMCPHelloURI}).Want(200)
	if r := c.delBody("/api/mcp-client/resources/subscribe", map[string]any{"serverName": missing, "uri": ctMCPHelloURI}).Want(200).Obj(); r["success"] != true {
		t.Fatalf("unsubscribe unknown server: %v", r)
	}

	// A resources/list_changed notification (triggered through the MCP
	// tool, via /api/tools/invoke) is relayed as resources_list_changed.
	mark = ws.mark()
	// route: POST /api/tools/invoke
	inv := c.post("/api/tools/invoke", map[string]any{"name": name + "__touch_resources", "args": map[string]any{}}).Want(200).Obj()
	if inv["error"] != nil {
		t.Fatalf("invoke touch_resources: %v", inv)
	}
	m = ws.waitFor(mark, 10*time.Second, "resources_list_changed", func(m map[string]any) bool {
		return m["type"] == "resources_list_changed" && dig(m, "data", "serverName") == name
	})
	assertShape(t, "resources_list_changed", m, obj{"type": "resources_list_changed", "data": obj{"serverName": name}, "timestamp": "string"})
}

func TestCtMCPClientRefreshReconnect(t *testing.T) {
	c := newClient(t)
	name := ctMCPServer(t, c)

	// route: POST /api/mcp-client/refresh
	r := c.post("/api/mcp-client/refresh", nil).Want(200).Obj()
	assertShape(t, "refresh", r, obj{"success": true, "servers": arr{obj{"name": "string", "initialized": "bool", "toolCount": "number", "resourceCount": "number"}}})
	if s := findBy(r["servers"].([]any), "name", name); s == nil || s["initialized"] != true || s["toolCount"] != 2.0 {
		t.Fatalf("refresh: our server %v", s)
	}

	// route: POST /api/mcp-client/reconnect/:name
	r = c.post("/api/mcp-client/reconnect/"+esc(name), nil).Want(200).Obj()
	assertShape(t, "reconnect", r, obj{"success": true, "servers": "array"})
	if s := findBy(r["servers"].([]any), "name", name); s == nil || s["initialized"] != true {
		t.Fatalf("reconnect: our server %v", s)
	}
	// Tools still answer after the reconnect.
	inv := c.post("/api/tools/invoke", map[string]any{"name": name + "__echo", "args": map[string]any{"text": "again"}}).Want(200).Obj()
	b, _ := json.Marshal(inv["result"])
	if !strings.Contains(string(b), "echo: again") {
		t.Fatalf("echo after reconnect: %s", b)
	}

	missing := uniq("ct-none")
	r = c.post("/api/mcp-client/reconnect/"+esc(missing), nil).Want(400).Obj()
	assertShape(t, "reconnect unknown", r, obj{"success": false, "error": `Server "` + missing + `" not found in config`})

	// A configured server whose command fails reports the failure.
	broken := uniq("ct-mcp-broken")
	t.Cleanup(func() { ctMCPRemove(t, c, broken) })
	c.post("/api/mcp-servers", map[string]any{"name": broken, "config": map[string]any{"command": "/nonexistent/ct-mcp-bin"}}).Want(201)
	eventually(t, 30*time.Second, "broken server listed", func() bool { return ctMCPStatus(c, broken) != nil })
	r = c.post("/api/mcp-client/reconnect/"+esc(broken), nil).Want(400).Obj()
	if r["success"] != false || str(r["error"]) == "" {
		t.Fatalf("reconnect broken: %v", r)
	}
	if s := ctMCPStatus(c, broken); s == nil || s["initialized"] != false || str(s["lastError"]) == "" {
		t.Fatalf("broken status: %v", s)
	}
}
