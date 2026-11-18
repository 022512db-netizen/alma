package ai

import "testing"

func TestTextGrowerKeepsSnapshots(t *testing.T) {
	var gs map[int]*textGrower
	var snaps []string
	cur := ""
	for i := 0; i < 1000; i++ {
		cur = growText(&gs, 0, cur, "w ")
		snaps = append(snaps, cur)
	}
	for i, s := range snaps {
		if len(s) != 2*(i+1) {
			t.Fatalf("snapshot %d = %d bytes", i, len(s))
		}
	}
	// A text the grower did not produce (replaced, or seeded) starts over.
	if got := growText(&gs, 0, "seed ", "x"); got != "seed x" || snaps[999][len(snaps[999])-2:] != "w " {
		t.Fatalf("got %q", got)
	}
	if got := growText(&gs, 0, snaps[3], "y"); got != "w w w w y" || snaps[4] != "w w w w w " {
		t.Fatalf("got %q, snapshot 4 = %q", got, snaps[4])
	}
}
