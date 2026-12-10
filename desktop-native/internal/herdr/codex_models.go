package herdr

import (
	"context"
	"strings"
)

// CodexEfforts are the reasoning levels Codex's /model takes as
// --reasoning=<level>, in its picker's order.
var CodexEfforts = []string{"low", "medium", "high", "xhigh"}

// AgentModelOption is one model GET /api/herdr/models lists: its ID (what
// /model takes) and the name the agent shows for it.
type AgentModelOption struct {
	ID, Label string
}

// Name is the label, else the ID.
func (m AgentModelOption) Name() string {
	if m.Label != "" {
		return m.Label
	}
	return m.ID
}

// AgentModels is GET /api/herdr/models?agent=: the models agent can run on
// (Codex's catalog for codex); nil when it can't say.
func (b *ChatBackend) AgentModels(ctx context.Context, agent string) []AgentModelOption {
	r, err := b.Get(ctx, "/api/herdr/models?agent="+chatEncodeURI(agent))
	if err != nil || !r.OK {
		return nil
	}
	return ParseAgentModels(chatJmap(r.JSON)["models"])
}

// ParseAgentModels reads the route's models list.
func ParseAgentModels(v any) []AgentModelOption {
	list, _ := v.([]any)
	var out []AgentModelOption
	for _, it := range list {
		m := chatJmap(it)
		id, _ := chatJstr(m["id"])
		if strings.TrimSpace(id) == "" || strings.ContainsAny(id, " \t\n") {
			continue
		}
		label, _ := chatJstr(m["label"])
		out = append(out, AgentModelOption{ID: id, Label: label})
	}
	return out
}

// CodexModelCommand is the /model line that switches a Codex session to
// model, at effort when one is given: codex takes "/model <slug>
// --reasoning=<level>" (0.172), and with no level sets the model's default.
func CodexModelCommand(model, effort string) string {
	cmd := "/model " + model
	if effort != "" {
		cmd += " --reasoning=" + effort
	}
	return cmd
}

// CodexModelNotices counts codex's "Model changed to …" notices on screen.
func CodexModelNotices(screen string) int {
	return strings.Count(PromptStripAnsi(screen), "Model changed to")
}

// CodexModelSwitched reports, from the screen before a /model line was sent
// and after, whether codex took it: one more "Model changed to …" notice.
// An older codex that takes no argument says "Unexpected argument" instead,
// and so does anything else it refuses: false.
func CodexModelSwitched(before, after string) bool {
	return CodexModelNotices(after) > CodexModelNotices(before)
}
