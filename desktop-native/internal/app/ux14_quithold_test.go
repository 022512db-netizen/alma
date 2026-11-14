package app

import (
	"testing"
	"time"
)

func TestUx14QuitHold(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	// One press holds back and shows the hint, which lingers then goes.
	var q quitHold
	if got := q.press(false, at(0)); got != qhHoldBack {
		t.Fatalf("first press = %v", got)
	}
	if show, _ := q.hint(at(1000)); !show {
		t.Fatal("no hint after a press")
	}
	if show, _ := q.hint(at(1300)); show {
		t.Fatal("the hint stayed")
	}
	// A second press long after holds back again.
	if got := q.press(false, at(2000)); got != qhHoldBack {
		t.Fatalf("late second press = %v", got)
	}
	// Pressed twice quickly: quits.
	if got := q.press(false, at(2400)); got != qhQuit {
		t.Fatalf("double press = %v", got)
	}

	// Held: repeats hold back until 1.2s, then the quit waits for quiet.
	q = quitHold{}
	q.press(false, at(0))
	for ms := 500; ms < 1200; ms += 100 {
		if got := q.press(true, at(ms)); got != qhHoldBack {
			t.Fatalf("repeat at %dms = %v", ms, got)
		}
	}
	if got := q.press(true, at(1200)); got != qhQuitQuiet {
		t.Fatalf("hold = %v", got)
	}
	if got := q.press(true, at(1300)); got != qhQuitQuiet {
		t.Fatalf("trailing repeat = %v", got)
	}
	if show, _ := q.hint(at(1300)); show {
		t.Fatal("the hint shows while quitting")
	}
	if d := q.quiet(); d != qhGrace {
		t.Fatalf("quiet = %v at a 100ms cadence", d)
	}
	// A slow repeat rate waits two cadences.
	q = quitHold{}
	q.press(false, at(0))
	q.press(true, at(900))
	q.press(true, at(1800))
	if d := q.quiet(); d != 1800*time.Millisecond {
		t.Fatalf("quiet = %v at a 900ms cadence", d)
	}

	// A short hold, released, then pressed again a while later: the hold
	// starts over.
	q = quitHold{}
	q.press(false, at(0))
	q.press(true, at(600))
	q.press(false, at(1500))
	if got := q.press(true, at(2000)); got != qhHoldBack {
		t.Fatalf("new hold = %v", got)
	}
}
