package herdr

import "testing"

// Amp can be started from the new-tab menu, on the computer and the phone.
// Alma reads no transcript of it, so it opens as its terminal.
func TestAmpOpensAsItsTerminal(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "amp" && k.Title == "Amp" {
			found = true
		}
	}
	if !found {
		t.Fatal("amp is missing from AgentKinds")
	}
	if PaneOpensAsChat(Pane{Agent: "amp"}) {
		t.Error("a new Amp pane opens as a chat Alma can't fill")
	}
	if got := PaneAgentName(Pane{Agent: "amp"}); got != "Amp" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
