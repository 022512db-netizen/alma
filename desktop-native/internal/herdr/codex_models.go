package herdr

import (
	"context"
	"slices"
	"strings"
	"unicode"
)

// CodexEfforts are the reasoning levels Codex's /model takes as
// --reasoning=<level>, in its picker's order.
var CodexEfforts = []string{"low", "medium", "high", "xhigh"}

// AgentModelOption is one model GET /api/herdr/models lists: its ID (what
// /model and --model take), the name the agent shows for it, the group it is
// listed under (pi's provider), what its catalog says of it, and the
// thinking levels it takes where they are its own (HasEfforts; none is a
// model that doesn't think) with the one it starts on.
type AgentModelOption struct {
	ID, Label, Group, Description string
	Efforts                       []string
	HasEfforts                    bool
	DefaultEffort                 string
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
		o := AgentModelOption{ID: id}
		o.Label, _ = chatJstr(m["label"])
		o.Group, _ = chatJstr(m["group"])
		o.Description, _ = chatJstr(m["description"])
		if l, ok := m["efforts"].([]any); ok {
			o.HasEfforts, o.Efforts = true, chatStrings(l)
		}
		o.DefaultEffort, _ = chatJstr(m["defaultEffort"])
		out = append(out, o)
	}
	return out
}

func chatStrings(l []any) []string {
	out := []string{}
	for _, v := range l {
		if s, ok := chatJstr(v); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// AgentLaunch is what GET /api/herdr/models says of starting an agent on a
// model and a thinking level: the models, the levels the agent takes, and
// the arguments that pick them ({model}, {effort} stand for the picks). A
// host that doesn't say (an older one, or an agent with no flag for it)
// leaves ModelArgs empty, and a new chat offers no pickers.
type AgentLaunch struct {
	Models                []AgentModelOption
	Efforts               []string
	ModelArgs, EffortArgs []string
}

// CanPick is whether the agent can be started on a model of the person's choosing.
func (l AgentLaunch) CanPick() bool { return len(l.ModelArgs) > 0 }

// Model is the listed model id, or nil.
func (l AgentLaunch) Model(id string) *AgentModelOption {
	for i := range l.Models {
		if l.Models[i].ID == id {
			return &l.Models[i]
		}
	}
	return nil
}

// EffortsFor is the levels model takes ("" = the agent's default model):
// its own where the host lists them, else the agent's; none when the agent
// can't be started on one.
func (l AgentLaunch) EffortsFor(model string) []string {
	if len(l.EffortArgs) == 0 {
		return nil
	}
	if m := l.Model(model); m != nil && m.HasEfforts {
		return m.Efforts
	}
	return l.Efforts
}

// ValidLaunchModel is whether id can go on the agent's command line as one
// word, and not be read as a flag.
func ValidLaunchModel(id string) bool {
	return id != "" && len(id) <= 200 && !strings.HasPrefix(id, "-") && strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// Args is the arguments that start the agent on model at effort ("" = its
// default), to follow StartArgs; a level the model doesn't take is left out.
func (l AgentLaunch) Args(model, effort string) []string {
	var out []string
	fill := func(tpl []string, key, v string) {
		for _, a := range tpl {
			out = append(out, strings.ReplaceAll(a, key, v))
		}
	}
	if model != "" && len(l.ModelArgs) > 0 && ValidLaunchModel(model) {
		fill(l.ModelArgs, "{model}", model)
	}
	if effort != "" && slices.Contains(l.EffortsFor(model), effort) {
		fill(l.EffortArgs, "{effort}", effort)
	}
	return out
}

// AgentLaunchOf is GET /api/herdr/models?agent= read whole; ok is false when
// the host couldn't be asked.
func (b *ChatBackend) AgentLaunchOf(ctx context.Context, agent string) (AgentLaunch, bool) {
	r, err := b.Get(ctx, "/api/herdr/models?agent="+chatEncodeURI(agent))
	if err != nil || !r.OK {
		return AgentLaunch{}, false
	}
	return ParseAgentLaunch(r.JSON), true
}

// ParseAgentLaunch reads the route's answer.
func ParseAgentLaunch(v any) AgentLaunch {
	m := chatJmap(v)
	l := AgentLaunch{Models: ParseAgentModels(m["models"])}
	if e, ok := m["efforts"].([]any); ok {
		l.Efforts = chatStrings(e)
	}
	launch := chatJmap(m["launch"])
	if t, ok := launch["model"].([]any); ok {
		l.ModelArgs = chatStrings(t)
	}
	if t, ok := launch["effort"].([]any); ok {
		l.EffortArgs = chatStrings(t)
	}
	if !slices.ContainsFunc(l.ModelArgs, func(a string) bool { return strings.Contains(a, "{model}") }) {
		l.ModelArgs = nil
	}
	if !slices.ContainsFunc(l.EffortArgs, func(a string) bool { return strings.Contains(a, "{effort}") }) {
		l.EffortArgs = nil
	}
	return l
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
