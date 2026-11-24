package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdsConv(tab string, st herdr.AgentStatus) herdr.Conversation {
	return herdr.Conversation{Tab: herdr.Tab{ID: tab}, Pane: herdr.Pane{Agent: "claude", AgentStatus: st}}
}

func hdsIDs(cs []herdr.Conversation) string {
	s := ""
	for _, c := range cs {
		s += c.Tab.ID + " "
	}
	return s
}

func TestHdsSections(t *testing.T) {
	a := &App{}
	blocked := hdsConv("b", herdr.StatusBlocked)
	working := hdsConv("w", herdr.StatusWorking)
	idle := hdsConv("i", herdr.StatusIdle)
	shell := herdr.Conversation{Tab: herdr.Tab{ID: "sh"}, Pane: herdr.Pane{AgentStatus: herdr.StatusWorking}} // no agent
	shown := []herdr.Conversation{blocked, working, idle, shell}

	wk, st := a.hdsSections(shown, []herdr.Conversation{blocked}, "")
	if hdsIDs(wk) != "w " || hdsIDs(st) != "i sh " {
		t.Fatalf("working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}

	// Opened while working, it stays in Working once done...
	a.hdsSections(shown, []herdr.Conversation{blocked}, "w")
	done := hdsConv("w", herdr.StatusDone)
	shown2 := []herdr.Conversation{blocked, done, idle}
	wk, st = a.hdsSections(shown2, []herdr.Conversation{blocked}, "w")
	if hdsIDs(wk) != "w " || hdsIDs(st) != "i " {
		t.Fatalf("pinned: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}
	// ...and settles once another is opened.
	wk, st = a.hdsSections(shown2, []herdr.Conversation{blocked}, "i")
	if len(wk) != 0 || hdsIDs(st) != "w i " {
		t.Fatalf("unpinned: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}

	// An open conversation that asks for input becomes a card; answered
	// and back at work, it lands in Working and stays there.
	wk, _ = a.hdsSections([]herdr.Conversation{blocked}, []herdr.Conversation{blocked}, "b")
	if len(wk) != 0 {
		t.Fatalf("a card is also a row: %q", hdsIDs(wk))
	}
	a.hdsSections([]herdr.Conversation{hdsConv("b", herdr.StatusWorking)}, nil, "b")
	wk, st = a.hdsSections([]herdr.Conversation{hdsConv("b", herdr.StatusIdle)}, nil, "b")
	if hdsIDs(wk) != "b " || len(st) != 0 {
		t.Fatalf("after the card: working %q settled %q", hdsIDs(wk), hdsIDs(st))
	}
}

func TestHdsSplitPinned(t *testing.T) {
	rows := []herdr.Conversation{hdsConv("a", herdr.StatusIdle), hdsConv("b", herdr.StatusBlocked), hdsConv("c", herdr.StatusWorking)}
	pinned, rest := hdsSplitPinned([]string{"c", "gone", "a"}, rows)
	if hdsIDs(pinned) != "c a " || hdsIDs(rest) != "b " {
		t.Fatalf("pinned %q rest %q", hdsIDs(pinned), hdsIDs(rest))
	}
	if hdsIDs(hdsWithout(rows, pinned)) != "b " {
		t.Fatalf("without %q", hdsIDs(hdsWithout(rows, pinned)))
	}
}

// A finished agent's dot is news: once read here it goes, though herdr still
// says done (it clears that only when the pane is looked at in herdr).
func TestHdsRowStatusReadDone(t *testing.T) {
	done := hdsConv("d", herdr.StatusDone)
	if got := hdsRowStatus(done); got != "" {
		t.Fatalf("read done row shows %q", got)
	}
	done.Unread = true
	if got := hdsRowStatus(done); got != herdr.StatusDone {
		t.Fatalf("unread done row shows %q", got)
	}
	for _, st := range []herdr.AgentStatus{herdr.StatusBlocked, herdr.StatusWorking} {
		if got := hdsRowStatus(hdsConv("x", st)); got != st {
			t.Fatalf("%s row shows %q", st, got)
		}
	}
	shell := herdr.Conversation{Pane: herdr.Pane{AgentStatus: herdr.StatusDone}, Unread: true} // no agent
	if got := hdsRowStatus(shell); got != "" {
		t.Fatalf("shell row shows %q", got)
	}
}

// A finished run, read or not, is not Needs you: scheduled checks finishing
// every few minutes buried Working there. It stays in Settled with its dot.
func TestHdsUrgentOnlyBlocked(t *testing.T) {
	a := &App{}
	blocked := hdsConv("b", herdr.StatusBlocked)
	done := hdsConv("d", herdr.StatusDone)
	done.Unread = true
	working := hdsConv("w", herdr.StatusWorking)
	shown := []herdr.Conversation{done, blocked, working}
	urgent := hdsUrgent(shown)
	if len(urgent) != 1 || urgent[0].Tab.ID != "b" {
		t.Fatalf("urgent %v", urgent)
	}
	wk, st := a.hdsSections(shown, urgent, "")
	if len(wk) != 1 || wk[0].Tab.ID != "w" || len(st) != 1 || st[0].Tab.ID != "d" {
		t.Fatalf("working %v settled %v", wk, st)
	}
	if hdsRowStatus(st[0]) != herdr.StatusDone {
		t.Fatal("the unread finished row lost its dot")
	}
}

// A tab's second agent is a row of its own: pinning the tab takes both,
// and the sections sort each by its own state (Discord: hanslin1666).
func TestHdsSecondAgentInTab(t *testing.T) {
	lead := hdsConv("t1", herdr.StatusWorking)
	agy := herdr.Conversation{Tab: herdr.Tab{ID: "t1"}, Key: "t1/p2", Pane: herdr.Pane{ID: "p2", Agent: "antigravity", AgentStatus: herdr.StatusIdle}}
	other := hdsConv("t2", herdr.StatusIdle)
	rows := []herdr.Conversation{lead, agy, other}
	pinned, rest := hdsSplitPinned([]string{"t1"}, rows)
	if len(pinned) != 2 || pinned[1].RowID() != "t1/p2" || len(rest) != 1 {
		t.Fatalf("pinned %+v rest %+v", pinned, rest)
	}
	if got := hdsWithout(rows, []herdr.Conversation{agy}); len(got) != 2 || got[0].RowID() != "t1" {
		t.Fatalf("without the second agent %+v", got)
	}
	a := &App{}
	wk, st := a.hdsSections(rows, nil, "")
	if len(wk) != 1 || wk[0].RowID() != "t1" || len(st) != 2 || st[0].RowID() != "t1/p2" {
		t.Fatalf("working %+v settled %+v", wk, st)
	}
	if u := hdsUrgent([]herdr.Conversation{lead, {Tab: herdr.Tab{ID: "t1"}, Key: "t1/p2", Pane: herdr.Pane{Agent: "antigravity", AgentStatus: herdr.StatusBlocked}}}); len(u) != 1 || u[0].RowID() != "t1/p2" {
		t.Fatalf("urgent %+v", u)
	}
}
