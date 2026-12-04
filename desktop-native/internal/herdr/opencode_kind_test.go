package herdr

import "testing"

// OpenCode can be started from the new-tab menu when it's installed, on the
// computer and the phone (Discord: treeMan). Alma reads no transcript of
// it, so it opens as its terminal.
func TestOpenCodeInNewTabMenu(t *testing.T) {
	found := false
	for _, k := range InstalledKinds([]AgentKind{"claude", "opencode"}) {
		if k.Kind == "opencode" && k.Title == "OpenCode" {
			found = true
		}
	}
	if !found {
		t.Fatal("an installed OpenCode is missing from the new-tab menu")
	}
	if PaneOpensAsChat(Pane{Agent: "opencode"}) {
		t.Error("a new OpenCode pane opens as a chat Alma can't fill")
	}
	if got := PaneAgentName(Pane{Agent: "opencode"}); got != "OpenCode" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
