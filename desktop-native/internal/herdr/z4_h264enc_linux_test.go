//go:build linux

package herdr

import (
	"testing"
	"time"
)

func TestZ4AVReopenDue(t *testing.T) {
	for _, c := range []struct {
		cur, want int
		since     time.Duration
		due       bool
	}{
		{1_000_000, 1_100_000, time.Hour, false},      // a small step: not worth a key frame
		{1_000_000, 1_500_000, time.Second, false},    // too soon after the last
		{1_000_000, 1_500_000, 3 * time.Second, true}, // grown well past
		{1_000_000, 700_000, 3 * time.Second, true},
		{1_000_000, 400_000, 0, true}, // halved: right away
		{1_000_000, 0, time.Hour, false},
	} {
		if got := z4AVReopenDue(c.cur, c.want, c.since); got != c.due {
			t.Errorf("%d -> %d after %v: %v", c.cur, c.want, c.since, got)
		}
	}
}
