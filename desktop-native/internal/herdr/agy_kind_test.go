package herdr

import "testing"

// An Antigravity tab can be started from the new-tab menu, and it opens
// on its terminal: Alma reads no transcript of agy's.
func TestAgyStartsAsATerminal(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "agy" {
			found = true
		}
	}
	if !found {
		t.Fatal("agy is missing from AgentKinds")
	}
	if PaneOpensAsChat(Pane{Agent: "agy"}) {
		t.Error("a new agy pane opens as a chat")
	}
	if !PaneOpensAsChat(Pane{Agent: "claude"}) {
		t.Error("a new claude pane doesn't open as a chat")
	}
	if got := PaneAgentName(Pane{Agent: "agy"}); got != "Antigravity" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
