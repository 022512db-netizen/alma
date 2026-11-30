package rearview

import "strings"

// toolWaypoints is rearview.ts TOOL_WAYPOINTS.
var toolWaypoints = map[string]string{
	"Bash": "bash", "Read": "read", "Edit": "edit", "MultiEdit": "edit", "Write": "write",
	"Glob": "glob", "Grep": "grep", "Task": "task", "Skill": "skill", "WebSearch": "websearch",
	"WebFetch": "webfetch", "run_script": "run_script", "TodoWrite": "todo", "send_file": "send_file",
}

// objectProtoKeys are the names TOOL_WAYPOINTS[name] reads off
// Object.prototype: a function, which visit's WAYPOINT_SET check drops.
var objectProtoKeys = map[string]bool{
	"constructor": true, "__defineGetter__": true, "__defineSetter__": true, "hasOwnProperty": true,
	"__lookupGetter__": true, "__lookupSetter__": true, "isPrototypeOf": true, "propertyIsEnumerable": true,
	"toString": true, "valueOf": true, "__proto__": true, "toLocaleString": true,
}

// ToolWaypoint is rearview.ts toolToWaypoint (G7 (d) step 4: a Node-less
// turn's visits of its direct MCP calls). "" is a name Node's visit drops.
func ToolWaypoint(name string) string {
	if w, ok := toolWaypoints[name]; ok {
		return w
	}
	if objectProtoKeys[name] {
		return ""
	}
	lower := strings.ToLower(name)
	switch {
	case waypoints[lower]:
		return lower
	case strings.HasPrefix(lower, "mcp__") || strings.Contains(lower, "__mcp") || strings.HasPrefix(lower, "mcp_"):
		return "mcp"
	case strings.HasPrefix(lower, "plugin--") || strings.HasPrefix(lower, "alma_"):
		return "plugin_tool"
	case strings.Contains(lower, "browser") || strings.HasPrefix(lower, "iab_"):
		return "browser"
	case strings.Contains(lower, "computer"):
		return "computer_use"
	case strings.Contains(lower, "image"):
		return "image"
	}
	return "tool"
}
