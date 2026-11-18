package settings

import "github.com/yetone/alma/server-go/internal/jsonx"

// The managed-agent half of a Task call's input resolution
// (electron/tools/managedAgents.ts subagentsEnabled and
// resolveManagedAgentProfile over getManagedAgentById).

// SubagentsEnabled is subagentsEnabled() for normalized agents settings n.
func SubagentsEnabled(n *jsonx.Object) (bool, error) {
	b, ok := n.Val("subagents").(bool)
	if !ok {
		return false, ErrAgentPromptNode
	}
	return b, nil
}

// ResolveManagedAgent is resolveManagedAgentProfile(agentID) for
// normalized agents settings n: the profile, or nil where Node's is null.
// ErrAgentPromptNode for what this port leaves to Node: a non-ASCII id that
// matches no profile exactly (the canonical lookup lowercases it) and
// profiles that are not shaped as normalizeManagedAgentsSettings makes them.
func ResolveManagedAgent(n *jsonx.Object, agentID string) (*jsonx.Object, error) {
	if agentID == "" {
		return nil, nil
	}
	enabled, ok := n.Val("enabled").(bool)
	if !ok {
		return nil, ErrAgentPromptNode
	}
	if !enabled {
		return nil, nil
	}
	list, ok := n.Val("profiles").([]any)
	if !ok {
		return nil, ErrAgentPromptNode
	}
	profiles := make([]*jsonx.Object, 0, len(list))
	for _, v := range list {
		o, ok := jsonx.AsObject(v)
		if !ok {
			return nil, ErrAgentPromptNode
		}
		if _, ok := o.Val("id").(string); !ok {
			return nil, ErrAgentPromptNode
		}
		profiles = append(profiles, o)
	}
	find := func(id string) *jsonx.Object {
		for _, p := range profiles {
			if p.Val("id").(string) == id {
				return p
			}
		}
		return nil
	}
	p := find(agentID)
	if p == nil {
		if !isASCIIString(agentID) {
			return nil, ErrAgentPromptNode
		}
		if canonical := normalizeAgentId(agentID, ""); canonical != "" && canonical != agentID {
			p = find(canonical)
		}
	}
	if p == nil || !jsonx.Truthy(p.Val("enabled")) {
		return nil, nil
	}
	return p, nil
}
