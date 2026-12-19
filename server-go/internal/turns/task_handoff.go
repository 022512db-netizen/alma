package turns

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// The Task call's handoff packet is told to the agent that runs it (Discord:
// jujuxia, #786). It was saved for the crew timeline only: a goal, a
// constraint or an acceptance check given there never reached the model.
// electron/tools/taskHandoffPrompt.ts writes the same text.

func handoffLine(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func handoffList(v any) []string {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "["):
			d, err := jsjson.DecodeString(s)
			if err != nil {
				return []string{s}
			}
			v = d
		case s == "":
			return nil
		default:
			return []string{s}
		}
	}
	a, _ := v.([]any)
	var out []string
	for _, x := range a {
		if s := handoffLine(x); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// taskHandoffText is taskHandoffText: the handoff as the agent reads it, or
// "" when it says nothing.
func taskHandoffText(h *jsjson.Object) string {
	if h == nil {
		return ""
	}
	get := func(k string) any { v, _ := h.Get(k); return v }
	var out []string
	one := func(label, k string) {
		if s := handoffLine(get(k)); s != "" {
			out = append(out, label+": "+s)
		}
	}
	many := func(label, k string) {
		if a := handoffList(get(k)); len(a) > 0 {
			out = append(out, label+":\n- "+strings.Join(a, "\n- "))
		}
	}
	one("Goal", "goal")
	many("Context", "context")
	many("Constraints", "constraints")
	one("Deliverable", "deliverable")
	many("Acceptance criteria", "acceptanceCriteria")
	many("Artifacts to inspect", "artifactRefs")
	one("Write back as", "writeBack")
	if len(out) == 0 {
		return ""
	}
	return "<handoff>\n" + strings.Join(out, "\n") + "\n</handoff>"
}

// taskPromptWithHandoff is the prompt with the handoff after it, as the
// agent runs it.
func taskPromptWithHandoff(prompt string, h *jsjson.Object) string {
	t := taskHandoffText(h)
	switch {
	case t == "":
		return prompt
	case strings.TrimSpace(prompt) == "":
		return t
	}
	return prompt + "\n\n" + t
}
