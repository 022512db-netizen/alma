package turnprep

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// An MCP tool Node calls itself (no mcp entry) is priced from Go's catalog
// when the catalog has it as Node sent it.
func TestMCPKnownPriced(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)
	def := nodebridge.TurnTool{Name: "magpie__find_tools", Type: "function", Description: "Find tools.", InputSchema: schema,
		MCP: &nodebridge.TurnMCPTool{Server: "magpie", Tool: "find_tools"}}
	sent := def
	sent.MCP = nil
	q := &Request{Tools: []string{"magpie__find_tools"}}
	p := &nodebridge.TurnPrepareResponse{Tools: []nodebridge.TurnTool{sent}}
	if _, why := goToolDefinitionTokens(q, p); why != "not a catalog built-in: magpie__find_tools" {
		t.Fatalf("no defs: %q", why)
	}
	q.MCPDefs = map[string]nodebridge.TurnTool{def.Name: def}
	n, why := goToolDefinitionTokens(q, p)
	want, _ := ToolDefinitionTokens([]nodebridge.TurnTool{def}, nil)
	if why != "" || n != want || n <= 0 {
		t.Fatalf("known: %v %q (want %v)", n, why, want)
	}
	if p.Tools[0].MCP != nil {
		t.Fatal("Node's tool written")
	}
	// Written otherwise than Go's catalog has it: not priced.
	p.Tools[0].Description = "Find tools!"
	if _, why := goToolDefinitionTokens(q, p); why == "" {
		t.Fatal("a different description priced")
	}
	// A resource tool stays as Node sent it.
	res := nodebridge.TurnTool{Name: "mcp_list_resources", Type: "function", Description: "d", InputSchema: schema, MCP: &nodebridge.TurnMCPTool{Resource: "list"}}
	q.MCPDefs[res.Name] = res
	res.MCP = nil
	if got := mcpKnown(q, []nodebridge.TurnTool{res}); got[0].MCP != nil {
		t.Fatal("resource tool marked")
	}
}
