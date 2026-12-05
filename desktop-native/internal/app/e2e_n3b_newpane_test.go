//go:build e2e

package app

import (
	"testing"
	"time"
)

// A pane made here (a new tab, a new workspace) opens on its terminal while
// its agent starts; once it is the agent's chat, the composer has the
// typing. herdr forgetting the agent for a moment and finding it again
// hands the typing back too.
func TestE2EN3bNewPaneFocus(t *testing.T) {
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.until(t, "the first pane", func() bool { return tt.HasText("Keep the ledger merge-only") })
	orig := hdcTestSelect
	starting := true
	var shell *hdcSel
	hdcTestSelect = func(a *App) *hdcSel {
		s := orig(a)
		if e.cur != "p2" || !starting {
			return s
		}
		if shell == nil {
			cp := *s
			cp.Pane.Agent, cp.Pane.SessionAgent, cp.Pane.SessionKind, cp.Pane.SessionID = "", "", "", ""
			shell = &cp
		}
		return shell
	}
	shown := func() string {
		if ps := e.a.hdcSt().panes["local:p2"]; ps != nil {
			return ps.shown
		}
		return ""
	}

	// The mode's crossfade runs on the tester's clock: advance it.
	settle := func(what string, cond func() bool) {
		t.Helper()
		for i := 0; !cond(); i++ {
			if i == 100 {
				t.Fatalf("timed out waiting for %s", what)
			}
			e.idle(100 * time.Millisecond)
		}
		e.idle(300 * time.Millisecond)
	}
	run := func(made bool) bool {
		e.cur, starting = "p1", true
		e.a.navigate("/agents")
		e.until(t, "the first pane", func() bool { return tt.HasText("Keep the ledger merge-only") })
		e.cur = "p2"
		if made {
			e.a.hdsOpenNewPane("local", "p2")
		} else {
			e.a.hdsOpenPane("local", "p2")
		}
		// The shell comes first, on its terminal.
		settle("the pane's terminal", func() bool { return shown() == "screen" })
		// The agent started: its chat.
		starting = false
		settle("the pane's chat", func() bool { return shown() == "chat" })
		on, _ := tt.TextInputActive()
		return on
	}
	// Only picked: the terminal had the typing, the chat leaves it be.
	if run(false) {
		t.Error("an old pane turning into a chat took the focus")
	}
	// Made here: the chat is ready to type into.
	if !run(true) {
		t.Fatal("the new chat's composer did not take the focus")
	}
	shot(t, tt, "n3b-newpane-focus")
	if _, ok := n3bTakeNewPane("p2"); ok {
		t.Error("the new pane's ask was not used up")
	}
}
