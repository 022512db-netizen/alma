package herdr

import "testing"

// xAI's Grok Build (its command is grok) can be started from the new-tab
// menu like the other agents (Discord: KazeM). Alma reads no transcript of
// it, so it opens as its terminal.
func TestGrokOpensAsItsTerminal(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "grok" && k.Title == "Grok Build" {
			found = true
		}
	}
	if !found {
		t.Fatal("grok is missing from AgentKinds")
	}
	if PaneOpensAsChat(Pane{Agent: "grok"}) {
		t.Error("a new Grok pane opens as a chat Alma can't fill")
	}
	if got := PaneAgentName(Pane{Agent: "grok"}); got != "Grok" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
