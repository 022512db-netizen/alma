package herdr

import "strings"

// The aliases Claude Code's /model takes, and the levels /effort takes, as
// the phone's model menu offers them (AgentModels.swift).
var (
	ClaudeModelAliases = []struct{ Alias, Name string }{{"fable", "Fable"}, {"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku"}}
	ClaudeEfforts      = []string{"low", "medium", "high", "xhigh", "max", "auto"}
)

// ModelChoice is one entry of a Claude Code session's model menu.
type ModelChoice struct {
	// Argument is what follows /model: an alias or a model ID; "" for one
	// that can't be sent (a name with a space in it).
	Argument string
	Name     string
	Checked  bool
}

// CurrentModel is the model in use: the transcript's, or before any reply
// what the session starts on.
func (s *AgentSettings) CurrentModel() string {
	if s.Model != "" {
		return s.Model
	}
	if s.DefaultModel != "" {
		return s.DefaultModel
	}
	return s.StartModel
}

// CurrentEffort is the effort in use: the transcript's, or what the session
// was started with.
func (s *AgentSettings) CurrentEffort() string {
	if s.Effort != "" {
		return s.Effort
	}
	return s.StartEffort
}

// ModelChoices are the four aliases, each named with the model the user
// pointed it at ("Sonnet → glm-4.6"); then the other models configured;
// and the model in use when it is none of those, so one entry is checked.
func (s *AgentSettings) ModelChoices() []ModelChoice {
	cur := strings.TrimSpace(s.CurrentModel())
	now := strings.ToLower(cur)
	same := func(m string) bool { return now != "" && strings.ToLower(m) == now }
	exactAlias := ""
	for _, m := range ClaudeModelAliases {
		if t, ok := s.Aliases[m.Alias]; ok && same(t) {
			exactAlias = m.Alias
			break
		}
	}
	exactConfigured := ""
	if exactAlias == "" {
		for _, m := range s.Configured {
			if same(m) {
				exactConfigured = m
				break
			}
		}
	}
	// A family only where the alias goes to Claude's own model.
	familyAlias := ""
	if exactAlias == "" && exactConfigured == "" && now != "" {
		for _, m := range ClaudeModelAliases {
			if strings.Contains(now, m.Alias) {
				if _, ok := s.Aliases[m.Alias]; !ok {
					familyAlias = m.Alias
				}
				break
			}
		}
	}
	var out []ModelChoice
	for _, m := range ClaudeModelAliases {
		checked := m.Alias == exactAlias || m.Alias == familyAlias
		if t, ok := s.Aliases[m.Alias]; ok {
			out = append(out, ModelChoice{Argument: m.Alias, Name: m.Name + " → " + ModelDisplayName(t), Checked: checked})
			continue
		}
		name := m.Name
		if checked {
			name = ModelDisplayName(cur)
		}
		out = append(out, ModelChoice{Argument: m.Alias, Name: name, Checked: checked})
	}
	mapped := map[string]bool{}
	for _, t := range s.Aliases {
		mapped[strings.ToLower(t)] = true
	}
	if exactAlias == "" && exactConfigured == "" && familyAlias == "" && cur != "" {
		arg := cur
		if strings.ContainsAny(cur, " \t") {
			arg = ""
		}
		out = append(out, ModelChoice{Argument: arg, Name: ModelDisplayName(cur), Checked: true})
	}
	seen := map[string]bool{}
	for _, m := range s.Configured {
		k := strings.ToLower(m)
		if mapped[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, ModelChoice{Argument: m, Name: ModelDisplayName(m), Checked: m == exactConfigured})
	}
	return out
}
