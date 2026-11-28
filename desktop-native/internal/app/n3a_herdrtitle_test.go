package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// sukkk (Discord, 11-28): on Windows a Claude Code pane has no title of its
// own, and the card kept saying "Claude Code is on it" after it had finished.
func TestN3aHerdrTitleSaysOnItOnlyWhileWorking(t *testing.T) {
	pane := &herdr.Pane{ID: "w1:p2"}
	cases := []struct {
		name   string
		pane   *herdr.Pane
		status herdr.AgentStatus
		gone   bool
		want   string
	}{
		{"working", pane, herdr.StatusWorking, false, "Claude Code is on it"},
		{"done", pane, herdr.StatusDone, false, "Claude Code"},
		{"idle", pane, herdr.StatusIdle, false, "Claude Code"},
		{"blocked", pane, herdr.StatusBlocked, false, "Claude Code"},
		{"not shown yet", nil, herdr.StatusUnknown, false, "Claude Code is on it"},
		{"closed", nil, herdr.StatusUnknown, true, "Claude Code"},
		{"titled", &herdr.Pane{ID: "w1:p2", Title: "Fix login"}, herdr.StatusDone, false, "Fix login"},
		{"turn titled", &herdr.Pane{ID: "w1:p2", Title: "Fix login", TurnTitle: "Add tests"}, herdr.StatusWorking, false, "Add tests"},
	}
	for _, c := range cases {
		if got := n3aHerdrTitle(c.pane, "claude", c.status, c.gone); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
