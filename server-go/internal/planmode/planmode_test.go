package planmode

import (
	"testing"
	"time"
)

func TestEnterKeepsSinceExitClears(t *testing.T) {
	n := time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)
	s := &State{now: func() time.Time { return n }}
	if a, since := s.Get(); a || since != nil {
		t.Fatalf("initial = %v %v", a, since)
	}
	_, first := s.Enter()
	if first == nil || *first != "2026-01-02T03:04:05.006Z" {
		t.Fatalf("since = %v", first)
	}
	n = n.Add(time.Hour)
	if _, again := s.Enter(); *again != *first {
		t.Fatalf("re-enter moved since: %v", *again)
	}
	a, last := s.Exit()
	if a || last == nil || *last != *first {
		t.Fatalf("exit = %v %v", a, last)
	}
	if a, since := s.Get(); a || since != nil {
		t.Fatalf("after exit = %v %v", a, since)
	}
}
