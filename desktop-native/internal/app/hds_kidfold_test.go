package app

import (
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// X: C2hhh1992761 — a lead that started many agents filled the list with
// them after they finished. Finished ones fold under one row; the open
// chat, one at work or asking, and agents a person opened stay rows.
func TestHdsKidsShownFoldsFinished(t *testing.T) {
	kid := func(id string, st herdr.AgentStatus, under, parent string) herdr.Conversation {
		return herdr.Conversation{Tab: herdr.Tab{ID: id}, Pane: herdr.Pane{ID: id + "p", Agent: "claude", AgentStatus: st, Parent: parent}, Under: under}
	}
	ids := func(cs []herdr.Conversation) (out []string) {
		for _, c := range cs {
			out = append(out, c.RowID())
		}
		return
	}
	kids := []herdr.Conversation{
		kid("w1", herdr.StatusDone, "lead", ""),
		kid("w2", herdr.StatusWorking, "lead", ""),
		kid("w3", herdr.StatusIdle, "lead", ""),
		kid("w4", herdr.StatusBlocked, "lead", ""),
		kid("h1", herdr.StatusDone, "", "leadp"), // hc run --bg helper
		kid("s1", herdr.StatusIdle, "", ""),      // a split a person opened
		kid("w5", herdr.StatusDone, "lead", ""),  // the open chat
	}
	shown, folded := hdsKidsShown(kids, "w5", false)
	if folded != 3 {
		t.Fatalf("folded = %d, want 3", folded)
	}
	if got, want := ids(shown), []string{"w2", "w4", "s1", "w5"}; !slices.Equal(got, want) {
		t.Fatalf("shown = %v, want %v", got, want)
	}
	all, folded := hdsKidsShown(kids, "w5", true)
	if folded != 3 || len(all) != len(kids) {
		t.Fatalf("open: %d shown, %d folded", len(all), folded)
	}
	// One finished child stays a row: a fold row would save nothing.
	one, folded := hdsKidsShown(kids[:2], "", false)
	if folded != 0 || len(one) != 2 {
		t.Fatalf("one finished: %d shown, %d folded", len(one), folded)
	}
}
