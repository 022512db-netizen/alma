package ledger

import "testing"

// A message the list held goes back where it stood, not at the end. A
// fetch that lacked the user's message (or the vanish guard putting it
// back) appended it below the reply streaming to it; that reply, no longer
// last, read as the end of the answer before it, its thinking as answer
// text, with the question under it (X: @JonahFu, after a compaction).

func TestReconcileKeepsHeldLiveRowInPlace(t *testing.T) {
	l := newL()
	l.MarkLiveWrite("user2") // written live after the fetch was requested
	prev := th(msg("user1", "user"), msg("assistant1", "assistant"), msg("user2", "user"),
		msg("compaction1", "assistant"), msg("assistant2", "assistant"))
	snap := th(msg("user1", "user"), msg("assistant1", "assistant"), msg("compaction1", "assistant"), msg("assistant2", "assistant"))
	r, dropped := l.ReconcileSnapshot(prev, snap, now0-1)
	if len(dropped) != 0 {
		t.Fatalf("dropped %v", dropped)
	}
	eq(t, ids(r), []string{"user1", "assistant1", "user2", "compaction1", "assistant2"})
}

func TestReconcileKeepsUnclaimedOptimisticInPlace(t *testing.T) {
	l := newL()
	opt := msg("optimistic-7", "user", mo{depth: ip(2), optimisticID: "optimistic-7"})
	prev := th(msg("user1", "user"), msg("assistant1", "assistant"), opt, msg("assistant2", "assistant"))
	snap := th(msg("user1", "user"), msg("assistant1", "assistant"), msg("assistant2", "assistant"))
	r, _ := l.ReconcileSnapshot(prev, snap, now0)
	eq(t, ids(r), []string{"user1", "assistant1", "optimistic-7", "assistant2"})
}

func TestReconcileHeldRowsKeepTheirOrder(t *testing.T) {
	l := newL()
	l.MarkLiveWrite("user2")
	l.MarkLiveWrite("user3")
	prev := th(msg("assistant1", "assistant"), msg("user2", "user"), msg("user3", "user"), msg("assistant2", "assistant"))
	snap := th(msg("assistant1", "assistant"), msg("assistant2", "assistant"))
	r, _ := l.ReconcileSnapshot(prev, snap, now0-1)
	eq(t, ids(r), []string{"assistant1", "user2", "user3", "assistant2"})
}

// A held row that was last stays last: the server's new rows go before it,
// as they did (a send whose echo has not come back yet).
func TestReconcileLastHeldRowStaysLast(t *testing.T) {
	l := newL()
	opt := msg("optimistic-8", "user", mo{depth: ip(2), optimisticID: "optimistic-8"})
	prev := th(msg("user1", "user"), msg("assistant1", "assistant"), opt)
	snap := th(msg("user1", "user"), msg("assistant1", "assistant"), msg("assistant1b", "assistant"))
	r, _ := l.ReconcileSnapshot(prev, snap, now0)
	eq(t, ids(r), []string{"user1", "assistant1", "assistant1b", "optimistic-8"})
}
