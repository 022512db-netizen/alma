package server

import "testing"

func TestG423PromptWhy(t *testing.T) {
	for why, want := range map[string]string{
		"prompt skills: auto skills with no typed text (Node may not reload its skills)": "prompt skills: auto skills with no typed text",
		"prompt skills: skills analysis: no answer":                                      "prompt skills: skills analysis: no answer",
		"prompt skills: skills analysis: Node ran its own (Go's fallback)":               "prompt skills: skills analysis: Node ran its own",
		"prompt skills: skills: open /x/secret: denied":                                  "prompt skills: skills",
		"prompt skills: herdr's offer gate (Node's) with no Node body to borrow it from": "prompt skills: offer gate",
		"prompt skills: messages: thread row: x":                                         "prompt skills: messages",
		"prompt prompt: ephemeral context: /x/y":                                         "prompt prompt: ephemeral context",
		"prompt history: model secret-model":                                             "prompt history",
		"prompt skills not answered in Go":                                               "prompt skills not answered in Go",
		"prompt skills: secret text":                                                     "prompt skills",
		"prompt refs: x/y: secret":                                                       "prompt refs",
		"prompt system: odd":                                                             "prompt",
		"prompt skills:x":                                                                "prompt skills",
	} {
		if got := idleWhyKind(why); got != want {
			t.Errorf("idleWhyKind(%q) = %q, want %q", why, got, want)
		}
	}
}
