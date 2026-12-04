package herdr

import "testing"

// Devin's CLI can be started from the new-tab menu, on the computer and the
// phone, and its pane is named as Devin (X: @deyun_ma). Alma reads no
// transcript of it, so it opens as its terminal.
func TestDevinOpensAsItsTerminal(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "devin" && k.Title == "Devin" {
			found = true
		}
	}
	if !found {
		t.Fatal("devin is missing from AgentKinds")
	}
	if PaneOpensAsChat(Pane{Agent: "devin"}) {
		t.Error("a new Devin pane opens as a chat Alma can't fill")
	}
	if got := PaneAgentName(Pane{Agent: "devin"}); got != "Devin" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
