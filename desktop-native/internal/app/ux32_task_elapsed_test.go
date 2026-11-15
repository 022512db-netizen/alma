package app

import (
	"testing"
	"time"
)

func TestUx32TaskClock(t *testing.T) {
	ux32Ends = map[string]int64{}
	start := int64(1_000_000)
	if s, next := ux32Clock("k", start, start+65_400, true, 0); s != "1m 05s" || next != 600*time.Millisecond {
		t.Fatalf("running: %q %v", s, next)
	}
	// It stops where it was seen to stop, and stays there.
	if s, next := ux32Clock("k", start, start+70_000, false, 0); s != "1m 10s" || next != 0 {
		t.Fatalf("finished: %q %v", s, next)
	}
	if s, _ := ux32Clock("k", start, start+500_000, false, 0); s != "1m 10s" {
		t.Fatalf("held: %q", s)
	}
	// The task's own duration wins; a task never seen running without
	// one shows no clock.
	if s, _ := ux32Clock("old", start, start+9e6, false, 42_000); s != "42s" {
		t.Fatalf("duration: %q", s)
	}
	if s, _ := ux32Clock("older", start, start+9e6, false, 0); s != "" {
		t.Fatalf("unknown: %q", s)
	}
	if s, _ := ux32Clock("nostart", 0, start, true, 0); s != "" {
		t.Fatalf("no start: %q", s)
	}
}
