package app

import "testing"

// TestArtBadgeSeen: the rail's dot is what changed since the tab was last
// shown, so a standing count (143 uncommitted files) stops showing once
// looked at (Discord: sukkk).
func TestArtBadgeSeen(t *testing.T) {
	s := &artState{}
	if artBadgeFresh(s, artTabDiff, 0) {
		t.Fatal("dot with no count")
	}
	if !artBadgeFresh(s, artTabDiff, 143) {
		t.Fatal("no dot for an unseen count")
	}
	s.open, s.tab = true, artTabDiff
	s.badgeSeen = map[string]int{artTabDiff: 143}
	artBadgeSeen(s) // count is 0 here (no writes): marks 0 seen
	if s.badgeSeen[artTabDiff] != 0 {
		t.Fatalf("seen = %d", s.badgeSeen[artTabDiff])
	}
	s.badgeSeen[artTabDiff] = 143
	if artBadgeFresh(s, artTabDiff, 143) {
		t.Fatal("dot stays after the tab was shown")
	}
	if !artBadgeFresh(s, artTabDiff, 144) {
		t.Fatal("no dot for a new change")
	}
	s.open = false
	artBadgeSeen(s)
	if s.badgeSeen[artTabDiff] != 143 {
		t.Fatal("a closed dock marked the count seen")
	}
}
