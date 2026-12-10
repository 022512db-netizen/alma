package turnprep

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// g35Safety holds the safety table for the test (as Go does once it met
// the MCP servers) and restores it after.
func g35Safety(t *testing.T, snap *mcpclient.Snapshot) {
	t.Helper()
	MCPSafety.mu.Lock()
	oldM, oldHeld := MCPSafety.m, MCPSafety.held
	MCPSafety.m, MCPSafety.held = nil, false
	MCPSafety.mu.Unlock()
	t.Cleanup(func() {
		MCPSafety.mu.Lock()
		MCPSafety.m, MCPSafety.held = oldM, oldHeld
		MCPSafety.mu.Unlock()
	})
	if snap != nil {
		MCPSafety.Update(snap)
	}
}

// TestG35ComposeMCPTools: an MCP tool Go holds the entry of is composed
// with its safety mode when Go calls it directly; otherwise the tools stay
// Node's, and a tool without an entry says why.
func TestG35ComposeMCPTools(t *testing.T) {
	const name = "srv__echo"
	def := nodebridge.TurnTool{Name: name, Type: "function", Description: "echo", InputSchema: []byte(`{"type":"object"}`),
		MCP: &nodebridge.TurnMCPTool{Server: "srv", Tool: "echo"}}
	env := map[string]string{}
	q := &Request{Tools: []string{name}, MCPDefs: map[string]nodebridge.TurnTool{name: def},
		Native: &NativeInputs{Getenv: func(k string) string { return env[k] }, Allowed: true, GOOS: "darwin", Skills: &nodebridge.TurnNativeSkills{}}}
	root := "/w"
	direct := &nodebridge.TurnMCPDirect{TimeoutMs: 1}
	run := func() *Composed {
		c := newComposed("workspacePath", "workspaceHostId")
		c.P.MCPDirect, c.P.WorkspacePath = direct, &root
		composeTools(q, c)
		return c
	}
	g35Safety(t, nil)
	if c := run(); c.Owned["tools"] || !strings.Contains(c.Not["tools"], "no safety mode") {
		t.Fatalf("safety not held: %q", c.Not["tools"])
	}
	g35Safety(t, &mcpclient.Snapshot{})
	c := run()
	if !c.Owned["tools"] || len(c.P.Tools) != 1 {
		t.Fatalf("composed: %q %+v", c.Not["tools"], c.P.Tools)
	}
	got := c.P.Tools[0]
	if got.MCP == nil || got.MCP.SafetyMode != DefaultSafetyMode(name) || got.MCP.Server != "srv" || got.Native != nil {
		t.Fatalf("entry: %+v %+v", got, got.MCP)
	}
	if q.MCPDefs[name].MCP.SafetyMode != "" {
		t.Fatal("the held entry was changed")
	}
	q.Native.Allowed = false
	if c := run(); c.Owned["tools"] || !strings.Contains(c.Not["tools"], "mcpDirectAllowed") {
		t.Fatalf("not allowed: %q", c.Not["tools"])
	}
	q.Native.Allowed = true
	native := q.Native
	q.Native, q.NativeWhy = nil, "plugins may take part"
	if c := run(); c.Owned["tools"] || c.Not["tools"] != "MCP tool "+name+": Node calls it (plugins may take part)" {
		t.Fatalf("no native inputs: %q", c.Not["tools"])
	}
	q.Native, q.NativeWhy = native, ""
	direct = nil
	if c := run(); c.Owned["tools"] || !strings.Contains(c.Not["tools"], "no mcpDirect") {
		t.Fatalf("no mcpDirect: %q", c.Not["tools"])
	}
	q.MCPDefs, q.MCPDefsWhy = nil, "the MCP state moved on since the catalog"
	if c := run(); c.Owned["tools"] || c.Not["tools"] != name+" is not a catalog built-in (MCP: the MCP state moved on since the catalog)" {
		t.Fatalf("no entry: %q", c.Not["tools"])
	}
}

// TestG35HistoryMCPReplay: a replayed MCP result is converted in Go with
// getMCPToolSet's toModelOutput unless it has binary content; a resource
// tool's result has none to apply.
func TestG35HistoryMCPReplay(t *testing.T) {
	const name = "srv__echo"
	mcp := map[string]nodebridge.TurnTool{
		name:                 {Name: name, MCP: &nodebridge.TurnMCPTool{Server: "srv", Tool: "echo"}},
		"mcp_read_resource":  {Name: "mcp_read_resource", MCP: &nodebridge.TurnMCPTool{Resource: "read"}},
		"mcp_list_resources": {Name: "mcp_list_resources", MCP: &nodebridge.TurnMCPTool{Resource: "list"}},
	}
	tools := []string{"Read", name, "mcp_read_resource"}
	out := func(content ...string) *jsonx.Object {
		l := []any{}
		for _, c := range content {
			v, err := jsonx.Parse([]byte(c))
			if err != nil {
				t.Fatal(err)
			}
			l = append(l, v)
		}
		o := jsonx.NewObject()
		o.Set("content", l)
		return o
	}
	part := func(typ string, output any) *jsonx.Object {
		p := historyPart(typ)
		if output != nil {
			p.Set("output", output)
		}
		return p
	}
	text := out(`{"type":"text","text":"hi"}`, `{"type":"resource","resource":{"uri":"x://a","text":"t"}}`)
	msgs := []any{historyMsg(part("tool-"+name, text), part("tool-Read", nil), part("tool-mcp_read_resource", out(`{"type":"image","data":"AA==","mimeType":"image/png"}`)), part("tool-"+name, text))}
	read, mcpTools, _, why := historyReadTools(msgs, tools, mcp)
	if why != "" || !reflect.DeepEqual(read, []string{"Read"}) || !reflect.DeepEqual(mcpTools, []string{name}) {
		t.Fatalf("got %v %v %q", read, mcpTools, why)
	}
	for _, bin := range []string{
		`{"type":"image","data":"AA==","mimeType":"image/png"}`,
		`{"type":"audio","data":"AA==","mimeType":"audio/wav"}`,
		`{"type":"resource","resource":{"uri":"x://a","blob":"AA=="}}`,
	} {
		// The binary one is a later call of a tool already seen.
		m := append(append([]any{}, msgs...), historyMsg(part("dynamic-tool", out(bin))))
		m[len(m)-1].(*jsonx.Object).Val("parts").([]any)[0].(*jsonx.Object).Set("toolName", name)
		// G270: Go converts it; the kill switch sends it to Node.
		if _, mt, _, why := historyReadTools(m, tools, mcp); why != "" || !reflect.DeepEqual(mt, []string{name}) {
			t.Fatalf("%s: %v %q", bin, mt, why)
		}
		t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "1")
		if _, _, _, why := historyReadTools(m, tools, mcp); !strings.Contains(why, "image, audio or blob") {
			t.Fatalf("%s: %q", bin, why)
		}
		t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "")
	}
	// Not selected this turn: the tool has no toModelOutput, any output.
	if _, mt, _, why := historyReadTools(msgs, []string{"Read"}, mcp); why != "" || len(mt) != 0 {
		t.Fatalf("unselected: %v %q", mt, why)
	}
	// Selected, but Go holds no entry: Node converts.
	if _, _, _, why := historyReadTools(msgs, tools, nil); !strings.Contains(why, "not a catalog built-in") {
		t.Fatalf("no entry: %q", why)
	}

	// composeHistory writes mcpTools into the wire; presend stays Node's.
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_HISTORY_IN_RUNNER": "1",
		"ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER": "1", "ALMA_GO_TURN_CONTEXTS": "1", "ALMA_GO_TURN_PROMPT_CACHE": "1"}
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Tail: &nodebridge.TurnSystemTail{},
		Messages: []any{historyMsg(part("tool-"+name, text))}, Tools: tools, MCPDefs: mcp, GalleryDir: "/d/gallery_cache"}
	vision := true
	c := newComposed("tools", "providerOptionsInGo", "turnContexts", "promptCacheInGo", "turnVisionInput")
	c.P.PromptCacheInGo, c.P.TurnVisionInput = true, &vision
	composeHistory(q, c)
	if !c.Owned["historyInGo"] || !strings.Contains(string(c.P.HistoryInGo), `"readTools":[],"mcpTools":["`+name+`"],"visionInput":true`) {
		t.Fatalf("wire: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
	if !reflect.DeepEqual(c.mcpTools, []string{name}) {
		t.Fatalf("mcpTools: %v", c.mcpTools)
	}
}
