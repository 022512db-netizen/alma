package turnprep

// The tool selection a send without a tool picker gets: electron/
// clientToolSelection.ts, for the idle driver's sends (server/
// idledrive.go). The iOS and Android apps have no tool picker: every send
// carries tools ["__auto__"] and no MCP servers, and is read the way the
// desktop composer would send it for the same thread (the thread's saved
// selection, else Settings → Chat's default tool selection).

// AutoTools is clientToolSelection.ts AUTO_TOOLS.
const AutoTools = "__auto__"

// AllBuiltInToolKeys is ALL_BUILT_IN_TOOL_KEYS, in definition order.
var AllBuiltInToolKeys = []string{
	"Task", "TodoWrite", "EnterPlanMode", "ExitPlanMode", "Skill", "SlashCommand", "Bash", "BashOutput", "KillShell",
	"Glob", "Grep", "Read", "Edit", "Write", "NotebookEdit", "WebFetch", "WebSearch", "ToolSearch",
}

// ClientMCPTool is one connected MCP server's tool (ID = buildMCPToolId).
type ClientMCPTool struct {
	ID, ServerName string
}

// PickerlessSend is isPickerlessSend: exactly ["__auto__"] and no MCP
// servers (unset, null or an empty list).
func PickerlessSend(tools, enabledMCP any) bool {
	l, ok := tools.([]any)
	if !ok || len(l) != 1 || l[0] != AutoTools {
		return false
	}
	switch m := enabledMCP.(type) {
	case nil:
		return true
	case []any:
		return len(m) == 0
	}
	return false
}

// ResolveClientToolSelection is resolveClientToolSelection: resolved ""
// keeps the send's own tools and servers; else the tools and servers it
// is read as ("thread", "thread-auto", "default-all", "default-none",
// "default-auto"). threadTools is chat_threads.tools parsed (a list,
// "__auto__" or nil); defaultSelection is settings.chat.defaultToolSelection.
func ResolveClientToolSelection(tools, enabledMCP, threadTools, defaultSelection any, mcp []ClientMCPTool) (outTools, outMCP any, resolved string) {
	if !PickerlessSend(tools, enabledMCP) {
		return tools, enabledMCP, ""
	}
	var allServers []any
	seen := map[string]bool{}
	for _, t := range mcp {
		if !seen[t.ServerName] {
			seen[t.ServerName] = true
			allServers = append(allServers, t.ServerName)
		}
	}
	if allServers == nil {
		allServers = []any{}
	}
	if l, ok := threadTools.([]any); ok {
		keys := []any{}
		picked := map[string]bool{}
		for _, k := range l {
			if s, ok := k.(string); ok {
				keys = append(keys, s)
				picked[s] = true
			}
		}
		servers := []any{}
		on := map[string]bool{}
		for _, t := range mcp {
			if picked[t.ID] && !on[t.ServerName] {
				on[t.ServerName] = true
				servers = append(servers, t.ServerName)
			}
		}
		return keys, servers, "thread"
	}
	if threadTools == AutoTools {
		return []any{AutoTools}, allServers, "thread-auto"
	}
	switch defaultSelection {
	case "all":
		all := make([]any, 0, len(AllBuiltInToolKeys)+len(mcp))
		for _, k := range AllBuiltInToolKeys {
			all = append(all, k)
		}
		for _, t := range mcp {
			all = append(all, t.ID)
		}
		return all, allServers, "default-all"
	case "none":
		return []any{}, []any{}, "default-none"
	}
	return []any{AutoTools}, allServers, "default-auto"
}
