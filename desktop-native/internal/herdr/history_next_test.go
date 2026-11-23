package herdr

import "testing"

func TestHistoryNextGrowsToMax(t *testing.T) {
	n, steps := HistoryNext(0), 1
	if n != HistoryLines {
		t.Fatalf("first read %d, want %d", n, HistoryLines)
	}
	for {
		next := HistoryNext(n)
		if next == 0 {
			break
		}
		if next <= n {
			t.Fatalf("after %d: %d, want more", n, next)
		}
		n, steps = next, steps+1
	}
	if n != HistoryMax || steps > 6 {
		t.Fatalf("ended at %d after %d reads, want %d", n, steps, HistoryMax)
	}
}
