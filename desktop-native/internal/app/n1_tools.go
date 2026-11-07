package app

// d3c79dbc: an "All tools" chat shows its MCP servers, and unchecking a
// server drops its tools (constants/tools.ts mcpServersOfTools, Main.tsx
// and Chat.tsx getDefaultToolSelection).

// n1DefaultToolSel is getDefaultToolSelection: settings.chat.
// defaultToolSelection, where "all" is every built-in tool plus the tools
// of every enabled MCP server.
func (a *App) n1DefaultToolSel() cmpSel {
	switch a.settingAt("chat.defaultToolSelection") {
	case "none":
		return cmpSel{}
	case "all":
		ids := append([]string(nil), cmpAllToolKeys...)
		on := map[string]bool{}
		for _, s := range a.cmp.mcpServers {
			if s.Enabled {
				on[s.Name] = true
			}
		}
		for _, t := range a.cmp.mcpTools {
			if on[t.ServerName] {
				ids = append(ids, t.ID)
			}
		}
		return cmpSel{ids: ids}
	}
	return cmpSel{auto: true}
}

// n1MCPServersOfTools is mcpServersOfTools: the MCP servers whose tools a
// selection contains, in tool order.
func (a *App) n1MCPServersOfTools(sel cmpSel) []string {
	if sel.auto || len(sel.ids) == 0 {
		return nil
	}
	in := make(map[string]bool, len(sel.ids))
	for _, id := range sel.ids {
		in[id] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range a.cmp.mcpTools {
		if in[t.ID] && !seen[t.ServerName] {
			seen[t.ServerName] = true
			out = append(out, t.ServerName)
		}
	}
	return out
}

// n1SeedMCPServers runs on entering a composer key: with no server chosen
// in this session, the picker shows the servers of the tools the chat
// sends (a persisted or default selection).
func (a *App) n1SeedMCPServers(key string) {
	if a.cmp.mcp == nil || a.cmp.mcp[key] != nil {
		return
	}
	if srv := a.n1MCPServersOfTools(a.cmpTools(key)); len(srv) > 0 {
		a.cmp.mcp[key] = srv
	}
}
