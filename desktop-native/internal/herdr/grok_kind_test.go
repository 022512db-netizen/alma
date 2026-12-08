package herdr

import "testing"

// Grok Build is in the new-tab menu, and its pane opens as a chat, read from its chat_history.jsonl
// (electron/herdr/grok-history.ts, Discord: KazeM); its slash commands stay
// on its terminal, and Alma can't restart it.
func TestGrokPaneOpensAsChat(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "grok" && k.Title == "Grok Build" {
			found = true
		}
	}
	if !found {
		t.Fatal("grok is missing from AgentKinds")
	}
	p := Pane{Agent: "grok", SessionAgent: "grok", SessionKind: "id", SessionID: "01a19751-b6a2-7172-b233-ebb9aaac02ba"}
	if !PaneHasChat(p) || !(ChatPane{Agent: "grok", SessionAgent: "grok", SessionKind: "id"}).HasChat() {
		t.Error("a Grok pane with its session shows no chat")
	}
	if !PaneOpensAsChat(Pane{Agent: "grok"}) || !(ChatPane{Agent: "grok"}).OpensAsChat() {
		t.Error("a new Grok pane opens as its terminal")
	}
	if PaneCanRestart(p) || (ChatPane{Agent: "grok", SessionAgent: "grok", SessionKind: "id"}).CanRestart() {
		t.Error("Grok offers Restart")
	}
	if !(ChatPane{Agent: "grok"}).CommandShowsOnScreen("/model") {
		t.Error("a Grok slash command is sent as a chat message")
	}
	if got := PaneAgentName(Pane{Agent: "grok"}); got != "Grok" {
		t.Errorf("PaneAgentName = %q", got)
	}
}
