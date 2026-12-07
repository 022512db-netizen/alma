package workspaces

import (
	"context"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AgentBoundary is what checkAgentAgainstBoundary (electron/projectCard.ts)
// reads of getProjectBoundary(threadId): the workspace label
// (`ws.name || ws.path`) and the non-empty restricted.agents allow list of
// the thread's project. agents is nil when the thread has no such list. An
// error means Node decides (a row or value this port leaves to it).
func (s *Service) AgentBoundary(ctx context.Context, threadID string) (name string, agents []string, err error) {
	return s.restrictedList(ctx, threadID, "agents")
}

// SkillsBoundary (G7 part 4) is goNativeSkillsConfig's reading of
// getProjectBoundary(threadId): the workspace label and the non-empty
// restricted.skills list (nil when the project has none).
func (s *Service) SkillsBoundary(ctx context.Context, threadID string) (name string, skills []string, err error) {
	return s.restrictedList(ctx, threadID, "skills")
}

// ModelsBoundary (G27 slice 5) is checkModelAgainstBoundary's reading of
// getProjectBoundary(threadId): the workspace label and the non-empty
// restricted.models list (nil when the project has none).
func (s *Service) ModelsBoundary(ctx context.Context, threadID string) (name string, models []string, err error) {
	return s.restrictedList(ctx, threadID, "models")
}

// restrictedList is getProjectBoundary(threadId)'s label and its
// restricted[key] list when that list is non-empty.
func (s *Service) restrictedList(ctx context.Context, threadID, key string) (name string, agents []string, err error) {
	if threadID == "" || threadID == "cli" || threadID == "ptc" {
		return "", nil, nil
	}
	db := s.db("chat_threads")
	if db == nil {
		return "", nil, errTurnProjectNode
	}
	wsID, err := threadWorkspaceID(ctx, db, threadID)
	if err != nil || wsID == "" {
		return "", nil, err
	}
	ws, err := byID(ctx, db, wsID)
	if err != nil {
		return "", nil, errTurnProjectNode
	}
	if ws == nil || ws.IsTemporary() {
		return "", nil, nil
	}
	p, _, err := storedJSON(ws.obj.Val("projectConfig"))
	if err != nil {
		return "", nil, err
	}
	cfg, err := parseConfig(p)
	if err != nil || cfg == nil {
		return "", nil, err
	}
	rs, ok := cfg.Val("restricted").(*jsonx.Object)
	if !ok {
		return "", nil, errTurnProjectNode
	}
	agents = strList(rs.Val(key))
	if len(agents) == 0 {
		return "", nil, nil
	}
	name = ws.Name()
	if name == "" {
		// `ws.name || ws.path`: a null path prints as "null".
		if pv, ok := ws.obj.Val("path").(string); ok {
			name = pv
		} else {
			name = "null"
		}
	}
	if !utf8.ValidString(name) {
		return "", nil, errTurnProjectNode
	}
	for _, a := range agents {
		if !utf8.ValidString(a) {
			return "", nil, errTurnProjectNode
		}
	}
	return name, agents, nil
}
