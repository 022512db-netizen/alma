package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The tool row's /model and /compact shortcuts are there only for an agent
// whose "/" list has them, and not while it works or asks (Discord: -。-).
func TestHdcQuickCommandsGate(t *testing.T) {
	a := New()
	defer a.Close()
	ps := &hdcPaneSt{sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1")}}
	for _, tc := range []struct {
		agent, status  string
		model, compact bool
	}{
		{"claude", "idle", true, true},
		{"codex", "done", true, true},
		{"pi", "idle", true, true},
		{"claude", "working", false, false},
		{"claude", "blocked", false, false},
		{"", "idle", false, false},
	} {
		pane := herdr.ChatPane{ID: "p", Agent: tc.agent, AgentStatus: tc.status}
		ps.sel.Pane = pane
		m, c := a.hdcQuickCommands(ps, pane, herdr.BuiltinSlashCommands(herdr.SlashAgent(pane.Agent, pane.SessionAgent)), func(string) {})
		if (m != nil) != tc.model || (c != nil) != tc.compact {
			t.Errorf("%s/%s: model %v compact %v, want %v %v", tc.agent, tc.status, m != nil, c != nil, tc.model, tc.compact)
		}
	}
	ps.sel.Backend = nil
	if m, c := a.hdcQuickCommands(ps, herdr.ChatPane{Agent: "claude"}, herdr.BuiltinSlashCommands("claude"), nil); m != nil || c != nil {
		t.Error("no backend, yet a shortcut")
	}
}
