package workspaces

import (
	"context"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ToolBoundary is what filterToolsByProjectBoundary (electron/projectCard.ts)
// reads of getProjectBoundary(threadId): whether the thread's project
// restricts anything (any of restricted.tools, mcpServers, models, agents,
// skills is non-empty), the workspace label (`ws.name || ws.path`) for the
// log line, and the restricted.tools and restricted.mcpServers allow lists
// (nil: unrestricted). An error means Node decides.
func (s *Service) ToolBoundary(ctx context.Context, threadID string) (restricted bool, name string, tools, mcpServers []string, err error) {
	if threadID == "" || threadID == "cli" || threadID == "ptc" {
		return false, "", nil, nil, nil
	}
	db := s.db("chat_threads")
	if db == nil {
		return false, "", nil, nil, errTurnProjectNode
	}
	wsID, err := threadWorkspaceID(ctx, db, threadID)
	if err != nil || wsID == "" {
		return false, "", nil, nil, err
	}
	ws, err := byID(ctx, db, wsID)
	if err != nil {
		return false, "", nil, nil, errTurnProjectNode
	}
	if ws == nil || ws.IsTemporary() {
		return false, "", nil, nil, nil
	}
	p, _, err := storedJSON(ws.obj.Val("projectConfig"))
	if err != nil {
		return false, "", nil, nil, err
	}
	cfg, err := parseConfig(p)
	if err != nil || cfg == nil {
		return false, "", nil, nil, err
	}
	r, ok := cfg.Val("restricted").(*jsonx.Object)
	if !ok {
		return false, "", nil, nil, errTurnProjectNode
	}
	hasAny := false
	for _, k := range []string{"tools", "mcpServers", "models", "agents", "skills"} {
		if l, _ := r.Val(k).([]any); len(l) > 0 {
			hasAny = true
		}
	}
	if !hasAny {
		return false, "", nil, nil, nil
	}
	for _, k := range []string{"tools", "mcpServers"} {
		l, _ := r.Val(k).([]any)
		for _, x := range l {
			if _, ok := x.(string); !ok {
				return false, "", nil, nil, errTurnProjectNode
			}
		}
	}
	tools, mcpServers = strList(r.Val("tools")), strList(r.Val("mcpServers"))
	if len(tools) == 0 {
		tools = nil
	}
	if len(mcpServers) == 0 {
		mcpServers = nil
	}
	name = ws.Name()
	if name == "" {
		if pv, ok := ws.obj.Val("path").(string); ok {
			name = pv
		} else {
			name = "null"
		}
	}
	return true, name, tools, mcpServers, nil
}
