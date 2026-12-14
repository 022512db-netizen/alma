package herdr

import "testing"

// Claude Code records /new and /reset, its names for /clear, as /clear in
// the new session: the chat must not stand in for them, or a "/new · Shown
// on the terminal" stayed below everything said after it.
func TestClaudeLocalCommandClearAliases(t *testing.T) {
	p := ChatPane{Agent: "claude"}
	for _, msg := range []string{"/new", "/reset", " /New ", "/clear", "/compact keep the plan"} {
		if got := p.ClaudeLocalCommand(msg); got != "" {
			t.Errorf("ClaudeLocalCommand(%q) = %q, want none", msg, got)
		}
	}
	if got := p.ClaudeLocalCommand("/status"); got != "status" {
		t.Errorf("ClaudeLocalCommand(/status) = %q, want status", got)
	}
}

// A codex pane herdr names no process for (Windows) still shows "/status"
// on its screen: its session says codex (Discord: sukkk, 2026-11-29).
func TestCommandShowsOnScreenBySession(t *testing.T) {
	p := ChatPane{SessionAgent: "codex", SessionKind: "id"}
	if !p.CommandShowsOnScreen("/status") {
		t.Fatal("codex session: /status should show on the screen")
	}
	if p.CommandShowsOnScreen("hello /status") {
		t.Fatal("a message is not a command")
	}
	if (ChatPane{SessionAgent: "claude"}).CommandShowsOnScreen("/status") {
		t.Fatal("claude records its commands")
	}
	if (ChatPane{SessionAgent: "claude"}).ClaudeLocalCommand("/cost") != "cost" {
		t.Fatal("claude session: /cost is a local command")
	}
}

// pi's /skill:<name> and /model stay in the chat: the skill is the user's
// message in the session, and /model's list shows as a question in the chat.
// Sent from the chat, they flipped the pane to its terminal (X: @Oxidane1).
func TestCommandOpensScreenPi(t *testing.T) {
	pi := ChatPane{Agent: "pi", SessionAgent: "pi", SessionKind: "path"}
	for _, m := range []string{"/skill:review the last commit", " /skill:review", "/model", "/model openai/gpt-5.2"} {
		if !pi.CommandShowsOnScreen(m) {
			t.Errorf("pi %q: still a command the session doesn't record as typed", m)
		}
		if pi.CommandOpensScreen(m) {
			t.Errorf("pi %q opens the terminal", m)
		}
	}
	for _, m := range []string{"/tree", "/settings", "/resume", "/skill:", "/modelx"} {
		if !pi.CommandOpensScreen(m) {
			t.Errorf("pi %q should open the terminal", m)
		}
	}
	if pi.CommandOpensScreen("fix /skill:review") {
		t.Error("a message is not a command")
	}
	omp := ChatPane{Agent: "omp", SessionAgent: "pi", SessionKind: "path"}
	if omp.CommandOpensScreen("/skill:review") {
		t.Error("omp's /skill: opens the terminal")
	}
	if !omp.CommandOpensScreen("/model") {
		t.Error("omp's /model is its own full-screen view")
	}
	if !(ChatPane{SessionAgent: "codex", SessionKind: "id"}).CommandOpensScreen("/model") {
		t.Error("codex's /model is answered on its screen")
	}
}
