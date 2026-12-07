package server

// G35: the wire entries of a turn's MCP tools, written in Go. Node's
// toolSchemas sends getMCPToolSet's tool as {name, type: "function",
// description, inputSchema: the zod round trip of the MCP inputSchema, mcp:
// {server, tool, safetyMode}} and the resource tools with {resource}; Go
// writes the same from the connections it holds (G22's zod port), so a turn
// whose MCP tools Go calls directly (B7) is composed without Node. A tool
// whose schema the port does not cover is left out (the turn stays Node's).
// Kill switch ALMA_NODE_MCP_DEFS=1.

import (
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// turnMCPDefs is the catalog's MCP tools' entries (without the safety mode,
// which composeTools adds), or why there are none. in is the turn_tools
// frame's input (its catalog request's mcpSeq), res the catalog's answer.
func (s *Server) turnMCPDefs(in, res *jsonx.Object) (map[string]nodebridge.TurnTool, string) {
	if os.Getenv("ALMA_NODE_MCP_DEFS") == "1" {
		return nil, "ALMA_NODE_MCP_DEFS=1"
	}
	if s.MCP == nil {
		return nil, "the MCP servers are Node's"
	}
	if res == nil {
		return nil, "no catalog"
	}
	req, isObj := jsonx.AsObject(in.Val("catalog"))
	if !isObj || req == nil {
		return nil, "no catalog request"
	}
	var seq float64
	ok := true
	switch v := req.Val("mcpSeq").(type) {
	case float64: // Node's frame
		seq = v
	case int64: // Go's own (turnbody)
		seq = float64(v)
	default:
		ok = false
	}
	snap := s.MCP.View()
	if !ok || snap == nil || float64(snap.Seq) != seq {
		return nil, "the MCP state moved on since the catalog"
	}
	return mcpDefsFrom(snap, res), ""
}

// mcpDefsFrom builds the entries of res.all's MCP tools from snap.
func mcpDefsFrom(snap *mcpclient.Snapshot, res *jsonx.Object) map[string]nodebridge.TurnTool {
	tools := map[string]*jsonx.Object{}
	server := map[string]string{}
	for _, sv := range snap.Servers {
		if !sv.Initialized {
			continue
		}
		for _, t := range sv.Tools {
			name, _ := t.Val("name").(string)
			id := mcpclient.ToolID(sv.Name, name)
			// {...a, ...b}: a later server's tool of the same id wins.
			tools[id], server[id] = t, sv.Name
		}
	}
	out := map[string]nodebridge.TurnTool{}
	all, _ := res.Val("all").([]any)
	for _, a := range all {
		e, ok := jsonx.AsObject(a)
		if !ok || e.Val("from") != "mcp" {
			continue
		}
		name, _ := e.Val("name").(string)
		def := nodebridge.TurnTool{Name: name, Type: "function"}
		var schema *jsonx.Object
		switch name {
		case "mcp_list_resources":
			def.Description, schema = mcpListResourcesDesc, mcpListResourcesSchema()
			def.MCP = &nodebridge.TurnMCPTool{Resource: "list"}
		case "mcp_read_resource":
			def.Description, schema = mcpReadResourceDesc, mcpReadResourceSchema()
			def.MCP = &nodebridge.TurnMCPTool{Resource: "read"}
		default:
			t := tools[name]
			if t == nil {
				continue
			}
			if d, has := t.Get("description"); has && d != nil {
				if _, ok := d.(string); !ok {
					continue // extractToolResultSafetyDirective on a non-string
				}
			}
			raw, ok := t.Val("name").(string)
			if !ok {
				continue
			}
			if schema, ok = mcpToolSchema(t); !ok {
				continue
			}
			def.Description = mcpclient.ToolDescription(t, server[name])
			def.MCP = &nodebridge.TurnMCPTool{Server: server[name], Tool: raw}
		}
		def.InputSchema = jsonx.Marshal(schema)
		out[name] = def
	}
	return out
}
