//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestCtG22ToolsList: GET /api/tools/list with an MCP server whose tools
// carry every schema shape jsonSchemaToZod reads. Node's answer is the
// zod v4 round trip; a Go server answers it itself (G22) and, in a
// contract run (ALMA_CT_SHADOW_READS=1), finds Node's answer identical.
func TestCtG22ToolsList(t *testing.T) {
	c := newClient(t)
	node, script := ctMCPScript(t)
	name := uniq("ct-schema")
	c.post("/api/mcp-servers", map[string]any{
		"name":   name,
		"config": map[string]any{"command": node, "args": []string{script, name, "schema"}},
	}).Want(201)
	t.Cleanup(func() { ctMCPRemove(t, c, name) })
	ctMCPWaitConnected(t, c, name)

	from := 0
	if b24HasLog(t) {
		from = b25LogLen(t)
	}
	var rich, bare, read map[string]any
	eventually(t, 20*time.Second, "the schema tools listed", func() bool {
		tools := c.get("/api/tools/list").Want(200).Obj()["tools"].([]any)
		rich, bare, read = findBy(tools, "name", name+"__schema_rich"), findBy(tools, "name", name+"__schema_bare"), findBy(tools, "name", "mcp_read_resource")
		return rich != nil && bare != nil && read != nil
	})
	in := rich["inputSchema"].(map[string]any)
	if in["$schema"] != "http://json-schema.org/draft-07/schema#" || in["additionalProperties"] != false {
		t.Fatalf("rich schema top: %v", in)
	}
	if b, _ := json.Marshal(in["required"]); string(b) != `["s","list"]` {
		t.Fatalf("rich required %s", b)
	}
	p := in["properties"].(map[string]any)
	if i := p["i"].(map[string]any); i["type"] != "integer" || i["maximum"] != 9007199254740991.0 {
		t.Fatalf("integer: %v", i)
	}
	if e := p["e"].(map[string]any); e["description"] != nil {
		t.Fatalf("enum kept its description: %v", e)
	}
	if b, _ := json.Marshal(p["untyped"]); string(b) != "{}" {
		t.Fatalf("untyped: %s", b)
	}
	if bare["description"] != "Tool from MCP server: "+name {
		t.Fatalf("bare description %v", bare["description"])
	}
	if b, _ := json.Marshal(read["inputSchema"].(map[string]any)["required"]); string(b) != `["server_name","uri"]` {
		t.Fatalf("mcp_read_resource required %s", b)
	}
	if ctServer() != "go" || !b24HasLog(t) {
		return
	}
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" {
		ctG22WakeNode(c) // the shadow asks a running Node only
	}
	eventually(t, 20*time.Second, "Go's tools list compared with Node's", func() bool {
		l := b24Log(t)
		if b26At(l, from, "[GoToolsList] Node's answer") >= 0 {
			return true
		}
		if b26At(l, from, "[GoToolsList] shadow identical") >= 0 || b26At(l, from, "[GoToolsList] shadow differs") >= 0 {
			return true
		}
		c.get("/api/tools/list").Want(200)
		return false
	})
	l := b24Log(t)
	if i := b26At(l, from, "[GoToolsList] shadow differs"); i >= 0 {
		t.Fatalf("Go's tools list differs from Node's: %.3000s", l[i:])
	}
	if b26At(l, from, "[GoToolsList] shadow identical") < 0 {
		t.Logf("Node answered (a plugin may register tools); no comparison")
	}
}
