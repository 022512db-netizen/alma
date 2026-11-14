//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCtToolsList(t *testing.T) {
	c := newClient(t)
	// route: GET /api/tools/list
	r := c.get("/api/tools/list").Want(200).Obj()
	assertShape(t, "tools/list", r, obj{"tools": arr{obj{"name": "string", "description": "string", "inputSchema?": "object|null"}}})
	tools := r["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("no tools")
	}
	if findBy(tools, "name", "run_script") != nil {
		t.Fatalf("run_script must not be listed")
	}
	for _, want := range []string{"Bash", "Read"} {
		if findBy(tools, "name", want) == nil {
			t.Fatalf("built-in tool %s missing from %d tools", want, len(tools))
		}
	}
	// Session mode needs a valid session/token.
	if r := c.get("/api/tools/list?session=ct-nope&token=bad").Want(401).Obj(); r["error"] != "Invalid PTC session or token" {
		t.Fatalf("bad session: %v", r)
	}
	c.get("/api/tools/list?token=bad").Want(401)
}

func TestCtToolsInvoke(t *testing.T) {
	c := newClient(t)
	// route: POST /api/tools/invoke
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"name": ""}, map[string]any{"name": 3}} {
		if r := c.post("/api/tools/invoke", bad).Want(400).Obj(); r["error"] != "Tool name is required" {
			t.Fatalf("invoke %v: %v", bad, r)
		}
	}
	missing := uniq("ct_missing_tool")
	if r := c.post("/api/tools/invoke", map[string]any{"name": missing}).Want(404).Obj(); r["error"] != "Tool not found or not invocable: "+missing {
		t.Fatalf("unknown tool: %v", r)
	}
	if r := c.post("/api/tools/invoke", map[string]any{"name": "Bash", "session": "ct-nope", "token": "bad"}).Want(401).Obj(); r["error"] != "Invalid PTC session or token" {
		t.Fatalf("bad session: %v", r)
	}

	// An MCP tool runs through the live registry and returns the MCP result.
	name := ctMCPServer(t, c)
	tools := c.get("/api/tools/list").Want(200).Obj()["tools"].([]any)
	echo := findBy(tools, "name", name+"__echo")
	if echo == nil || dig(echo, "inputSchema", "properties", "text") == nil {
		t.Fatalf("MCP echo tool not listed: %v", echo)
	}
	r := c.post("/api/tools/invoke", map[string]any{"name": name + "__echo", "args": map[string]any{"text": "ct-hi"}}).Want(200).Obj()
	b, _ := json.Marshal(r["result"])
	if r["error"] != nil || !strings.Contains(string(b), "echo: ct-hi") {
		t.Fatalf("invoke echo: %v", r)
	}
	// ad-hoc context with an unknown thread still runs.
	r = c.post("/api/tools/invoke", map[string]any{
		"name": name + "__echo", "args": map[string]any{"text": "ctx"},
		"context": map[string]any{"threadId": uniq("ct-thread"), "source": "ct"},
	}).Want(200).Obj()
	if b, _ := json.Marshal(r["result"]); !strings.Contains(string(b), "echo: ctx") {
		t.Fatalf("invoke with context: %v", r)
	}
}
