package turnprep

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func mcpTool(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

// TestG7SafetyOverrides: the override table as getMCPToolSet fills it.
func TestG7SafetyOverrides(t *testing.T) {
	MCPSafety.mu.Lock()
	oldM, oldHeld := MCPSafety.m, MCPSafety.held
	MCPSafety.m, MCPSafety.held = nil, false
	MCPSafety.mu.Unlock()
	t.Cleanup(func() {
		MCPSafety.mu.Lock()
		MCPSafety.m, MCPSafety.held = oldM, oldHeld
		MCPSafety.mu.Unlock()
	})
	if _, ok := MCPSafety.Mode("srv__echo"); ok {
		t.Fatal("an MCP name resolved before Go met the servers")
	}
	if m, ok := MCPSafety.Mode("Grep"); !ok || m != "compact" {
		t.Fatal(m)
	}
	snap := &mcpclient.Snapshot{Servers: []mcpclient.ServerState{
		{Name: "srv", Initialized: true, Tools: []*jsonx.Object{
			mcpTool(t, `{"name":"a","_meta":{"alma/outputSafetyMode":"passthrough"},"description":"[alma-output-safety: exact]"}`),
			mcpTool(t, `{"name":"b","_meta":{"alma/outputSafetyMode":"bogus"},"description":"x [alma-output-safety: exact] y"}`),
			mcpTool(t, `{"name":"c","description":"[alma-output-safety: EXACT]"}`),
		}},
		{Name: "off", Initialized: false, Tools: []*jsonx.Object{mcpTool(t, `{"name":"z","description":"[alma-output-safety: exact]"}`)}},
	}}
	MCPSafety.Update(snap)
	for name, want := range map[string]string{"srv__a": "passthrough", "srv__b": "exact", "srv__c": "compact", "off__z": "compact", "Read": "exact", "XScreenshot": "passthrough"} {
		if m, _ := MCPSafety.Mode(name); m != want {
			t.Errorf("%s: %s, want %s", name, m, want)
		}
	}
	// A tool gone from the server keeps its entry (Node never clears it);
	// one met without a mode loses it.
	snap.Servers[0].Tools = []*jsonx.Object{mcpTool(t, `{"name":"b"}`)}
	MCPSafety.Update(snap)
	if m, _ := MCPSafety.Mode("srv__a"); m != "passthrough" {
		t.Error("srv__a", m)
	}
	if m, _ := MCPSafety.Mode("srv__b"); m != "compact" {
		t.Error("srv__b", m)
	}

	buf := captureLog(t)
	p := &nodebridge.TurnPrepareResponse{ThreadID: "t", Tools: []nodebridge.TurnTool{
		{Name: "Read", Native: &nodebridge.TurnNativeTool{Kind: "Read", SafetyMode: "exact"}},
		{Name: "Memo"},
		{Name: "srv__a", MCP: &nodebridge.TurnMCPTool{Server: "srv", Tool: "a", SafetyMode: "passthrough"}},
	}}
	native := p.Tools[0].Native
	o, ok := checkSafety(p)
	if !ok || !o.Agrees || p.Tools[0].Native == native {
		t.Fatalf("%+v", o)
	}
	if got, _ := json.Marshal(p.Tools); string(got) != `[{"name":"Read","type":"","inputSchema":null,"native":{"kind":"Read","safetyMode":"exact"}},{"name":"Memo","type":"","inputSchema":null},{"name":"srv__a","type":"","inputSchema":null,"mcp":{"server":"srv","tool":"a","safetyMode":"passthrough"}}]` {
		t.Fatal(string(got))
	}
	p.Tools[2].MCP.SafetyMode = "compact"
	if o, _ := checkSafety(p); o.Agrees || !strings.Contains(o.Diff, `go "passthrough\"}", node "compact\"}"`) {
		t.Fatalf("%+v", o)
	}
	if _, ok := checkSafety(&nodebridge.TurnPrepareResponse{Tools: []nodebridge.TurnTool{{Name: "Memo"}}}); ok {
		t.Fatal("a turn with no tagged tool compared")
	}
	_ = buf
}
