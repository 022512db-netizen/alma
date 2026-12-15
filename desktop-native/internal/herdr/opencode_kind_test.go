package herdr

import "testing"

// OpenCode can be started from the new-tab menu when it's installed, on the
// computer and the phone (Discord: treeMan). Its new tab opens as a chat
// before OpenCode has a session (it makes one at the first message), as
// agy's does; Alma can't restart it.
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
	if !PaneOpensAsChat(Pane{Agent: "opencode"}) || !(ChatPane{Agent: "opencode"}).OpensAsChat() {
		t.Error("a new OpenCode pane opens as its terminal")
	}
	if PaneCanRestart(Pane{Agent: "opencode", SessionAgent: "opencode", SessionKind: "id"}) {
		t.Error("OpenCode offers Restart")
	}
	if got := PaneAgentName(Pane{Agent: "opencode"}); got != "OpenCode" {
		t.Errorf("PaneAgentName = %q", got)
	}
	if got := (ChatPane{Agent: "opencode"}).AgentName(); got != "OpenCode" {
		t.Errorf("ChatPane.AgentName(opencode) = %q", got)
	}
	if got := (ChatPane{Agent: "grok"}).AgentName(); got != "Grok" {
		t.Errorf("ChatPane.AgentName(grok) = %q", got)
	}
}
