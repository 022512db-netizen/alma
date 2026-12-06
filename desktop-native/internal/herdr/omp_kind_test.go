package herdr

import "testing"

// omp (oh-my-pi) can be started from the new-tab menu; it keeps pi's
// session files, so the server labels its session as pi's and it opens as
// a chat; the computer reopens it with `omp --resume <file>` (X: @fafayy99).
func TestOmpOpensAsAChat(t *testing.T) {
	found := false
	for _, k := range AgentKinds {
		if k.Kind == "omp" {
			found = true
		}
	}
	if !found {
		t.Fatal("omp is missing from AgentKinds")
	}
	if !PaneOpensAsChat(Pane{Agent: "omp"}) {
		t.Error("a new omp pane doesn't open as a chat")
	}
	named := Pane{Agent: "omp", SessionAgent: "pi", SessionKind: "path", SessionID: "/Users/u/.omp/agent/sessions/x.jsonl"}
	if !PaneHasChat(named) {
		t.Error("an omp pane with its session has no chat")
	}
	if !PaneCanRestart(named) {
		t.Error("an omp pane offers no restart")
	}
	if got := PaneAgentName(named); got != "omp" {
		t.Errorf("PaneAgentName(omp with pi's session) = %q", got)
	}
	cp := ChatPane{Agent: "omp", SessionAgent: "pi", SessionKind: "path", SessionID: named.SessionID}
	if !cp.HasChat() || !cp.CanRestart() || cp.AgentName() != "omp" || !cp.CommandShowsOnScreen("/model") {
		t.Errorf("ChatPane: HasChat=%v CanRestart=%v AgentName=%q", cp.HasChat(), cp.CanRestart(), cp.AgentName())
	}
	if got := PaneAgentName(Pane{Agent: "omp"}); got != "omp" {
		t.Errorf("PaneAgentName = %q", got)
	}
}

// An omp pane's "/" list is omp's, though its session is given out as pi's.
func TestOmpSlashCommands(t *testing.T) {
	omp := Pane{Agent: "omp", SessionAgent: "pi", SessionKind: "path"}
	if got := SlashAgent(omp.Agent, omp.SessionAgent); got != "omp" {
		t.Fatalf("SlashAgent(omp) = %q", got)
	}
	if got := SlashAgent("pi", "pi"); got != "pi" {
		t.Fatalf("SlashAgent(pi) = %q", got)
	}
	if got := SlashAgent("claude", ""); got != "claude" {
		t.Fatalf("SlashAgent(claude) = %q", got)
	}
	names := map[string]bool{}
	for _, c := range BuiltinSlashCommands("omp") {
		names[c.Name] = true
	}
	for _, n := range []string{"model", "compact", "plan", "handoff", "quit"} {
		if !names[n] {
			t.Errorf("omp's built-ins lack /%s", n)
		}
	}
	// /tree opens omp's full-screen view: listed, and answered on the
	// pane's screen (Discord: SayaGoodBye).
	if !names["tree"] {
		t.Error("omp's built-ins lack /tree")
	}
	if !(ChatPane{Agent: "omp", SessionAgent: "pi"}).CommandShowsOnScreen("/tree") {
		t.Error("omp's /tree isn't answered on the pane's screen")
	}
}

// agy's "/" offers its own commands, as its terminal does (Discord: sukkk,
// 2026-11-29: typing "/" in an agy chat showed nothing).
func TestAgySlashCommands(t *testing.T) {
	got := MatchSlashCommands(MergeSlashCommands(BuiltinSlashCommands(SlashAgent("agy", "agy")), nil), "")
	if len(got) < 40 {
		t.Fatalf("agy has %d commands", len(got))
	}
	for _, want := range []string{"model", "compact", "resume", "goal", "plan", "skills"} {
		if m := MatchSlashCommands(got, want); len(m) == 0 || m[0].Name != want {
			t.Errorf("/%s: %v", want, m)
		}
	}
}
