package turnprep

// G7 step 4.2, the per-tool safety modes begin tags (toolSafetyMode on a
// native or direct MCP tool): getToolResultSafetyMode, with
// toolResultCleaner.ts's runtime override table. Node fills the table from
// each MCP tool's metadata (getMCPToolSet: `_meta["alma/outputSafetyMode"]`,
// else the description's `[alma-output-safety: …]` directive) and from
// plugin tools; it only ever sets or deletes the names it meets, so an entry
// outlives its tool. Go keeps the same table (MCPSafety), updated from the
// MCP servers Go holds when a turn's tools are built.

import (
	"bytes"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

var (
	exactTools   = map[string]bool{"AttemptCompletion": true, "CreateThread": true, "DeleteThread": true, "EnterPlanMode": true, "ExitPlanMode": true, "Read": true, "ReadSettings": true, "ReadThread": true, "Recall": true, "Skill": true, "SlashCommand": true, "Task": true, "TaskOutput": true, "TodoWrite": true, "ToolSearch": true, "UpdateSettings": true}
	compactTools = map[string]bool{"Bash": true, "BashOutput": true, "BrowserEval": true, "BrowserRead": true, "BrowserReadDom": true, "ChromeRelayEval": true, "ChromeRelayRead": true, "ChromeRelayReadDom": true, "Glob": true, "Grep": true, "WebFetch": true, "WebSearch": true, "run_script": true}
)

// CompactTool reports a name in COMPACT_TOOLS.
func CompactTool(name string) bool { return compactTools[name] }

// DefaultSafetyMode is getToolResultSafetyMode without the overrides.
func DefaultSafetyMode(name string) string {
	switch {
	case name == "Screenshot" || name == "BrowserScreenshot" || name == "ChromeRelayScreenshot" || strings.HasSuffix(name, "Screenshot"):
		return "passthrough"
	case exactTools[name]:
		return "exact"
	case compactTools[name]:
		return "compact"
	case strings.Contains(name, "__"):
		return "compact"
	}
	return "exact"
}

// SafetyOverrides is toolSafetyModeOverrides.
type SafetyOverrides struct {
	mu sync.Mutex
	m  map[string]string
	// held: Go has met the MCP servers (an override table Node's agrees with).
	held bool
}

// MCPSafety is the process's table (Node's is module state too).
var MCPSafety SafetyOverrides

func validMode(v any) string {
	if s, ok := v.(string); ok && (s == "exact" || s == "compact" || s == "passthrough") {
		return s
	}
	return ""
}

// mcpToolMode is resolveMCPToolMetadata's outputSafetyMode ("" for none).
func mcpToolMode(tool *jsonx.Object) string {
	if meta, ok := jsonx.AsObject(tool.Val("_meta")); ok {
		if m := validMode(meta.Val("alma/outputSafetyMode")); m != "" {
			return m
		}
	}
	desc, _ := tool.Val("description").(string)
	return validMode(mcpclient.SafetyDirective(desc))
}

// Update is getMCPToolSet's setToolResultSafetyModeOverride for each tool of
// each initialized server.
func (s *SafetyOverrides) Update(snap *mcpclient.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.held = true
	if snap == nil {
		return
	}
	for _, srv := range snap.Servers {
		if !srv.Initialized {
			continue
		}
		for _, t := range srv.Tools {
			name, _ := t.Val("name").(string)
			id := mcpclient.ToolID(srv.Name, name)
			if m := mcpToolMode(t); m != "" {
				s.m[id] = m
			} else {
				delete(s.m, id)
			}
		}
	}
}

// Mode is getToolResultSafetyMode(name); ok=false when Go has not met the
// MCP servers and name could carry an MCP server's override.
func (s *SafetyOverrides) Mode(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.m[name]; ok {
		return m, true
	}
	if !s.held && strings.Contains(name, "__") {
		return "", false
	}
	return DefaultSafetyMode(name), true
}

// checkSafety compares the safety mode begin tagged on each native and
// direct MCP tool with Go's resolution, and adopts Go's when all agree.
func checkSafety(p *nodebridge.TurnPrepareResponse) (Outcome, bool) {
	o := Outcome{Part: "safety modes"}
	goModes := jsonx.NewObject()
	nodeModes := jsonx.NewObject()
	for _, t := range p.Tools {
		var node string
		switch {
		case t.Native != nil:
			node = t.Native.SafetyMode
		case t.MCP != nil:
			node = t.MCP.SafetyMode
		default:
			continue
		}
		m, ok := MCPSafety.Mode(t.Name)
		if !ok {
			o.Why = "the MCP servers are Node's"
			return o, true
		}
		goModes.Set(t.Name, m)
		nodeModes.Set(t.Name, node)
	}
	if goModes.Len() == 0 {
		return o, false
	}
	a, b := jsonx.Marshal(goModes), jsonx.Marshal(nodeModes)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o, true
	}
	o.Agrees = true
	for i := range p.Tools { // adopted
		t := &p.Tools[i]
		m, _ := goModes.Val(t.Name).(string)
		switch {
		case t.Native != nil:
			n := *t.Native
			n.SafetyMode = m
			t.Native = &n
		case t.MCP != nil:
			n := *t.MCP
			n.SafetyMode = m
			t.MCP = &n
		}
	}
	return o, true
}
