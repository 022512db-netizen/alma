package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdsPickIn(t *testing.T) {
	cv := func(tab, pane string, st herdr.AgentStatus) herdr.Conversation {
		return herdr.Conversation{Tab: herdr.Tab{ID: tab}, Pane: herdr.Pane{ID: pane, TabID: tab, Agent: "claude", AgentStatus: st}, Key: tab}
	}
	list := []herdr.Conversation{cv("t1", "p1", herdr.StatusDone), cv("t2", "p2", herdr.StatusWorking), cv("t3", "p3", herdr.StatusBlocked)}
	if _, keep := hdsPickIn(list, "p1", ""); !keep {
		t.Fatal("the open one is in the project: keep it")
	}
	if p, _ := hdsPickIn(list, "other", "p1"); p != "p3" {
		t.Fatalf("waiting on you first, got %q", p)
	}
	list[2].Pane.AgentStatus = herdr.StatusDone
	if p, _ := hdsPickIn(list, "other", "p1"); p != "p2" {
		t.Fatalf("then at work, got %q", p)
	}
	list[1].Pane.AgentStatus = herdr.StatusIdle
	if p, _ := hdsPickIn(list, "other", "p3"); p != "p3" {
		t.Fatalf("then the last open there, got %q", p)
	}
	if p, _ := hdsPickIn(list, "other", "gone"); p != "p1" {
		t.Fatalf("then its first, got %q", p)
	}
	if p, keep := hdsPickIn(nil, "other", ""); p != "" || keep {
		t.Fatalf("none: empty page, got %q %v", p, keep)
	}
}
