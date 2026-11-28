package userwait

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestTracker(t *testing.T) {
	now := time.Unix(0, 0)
	tr := &Tracker{now: func() time.Time { return now }}
	if w, tot := tr.State("t1"); w || tot != 0 {
		t.Fatal(w, tot)
	}
	end1 := tr.Begin("t1")
	now = now.Add(time.Minute)
	end2 := tr.Begin("t1") // two cards at once count once
	now = now.Add(time.Minute)
	end1()
	end1()
	if w, tot := tr.State("t1"); !w || tot != 2*time.Minute {
		t.Fatal(w, tot)
	}
	now = now.Add(time.Minute)
	end2()
	now = now.Add(time.Hour)
	if w, tot := tr.State("t1"); w || tot != 3*time.Minute {
		t.Fatal(w, tot)
	}
	if w, _ := tr.State("t2"); w {
		t.Fatal("t2 waits")
	}
	tr.Begin("")()
}

// A clock that comes due while the user is being waited on holds until
// the wait ends, then fires after the active time it still owes.
func TestAfterActiveHoldsDuringWait(t *testing.T) {
	old := idleRecheck
	idleRecheck = 20 * time.Millisecond
	t.Cleanup(func() { idleRecheck = old })
	var tr Tracker
	state := func() (bool, time.Duration) { return tr.State("t") }
	var fired atomic.Bool
	start := time.Now()
	var at atomic.Int64
	end := tr.Begin("t")
	AfterActive(100*time.Millisecond, state, func() { at.Store(int64(time.Since(start))); fired.Store(true) })
	time.Sleep(300 * time.Millisecond)
	if fired.Load() {
		t.Fatal("fired while waiting on the user")
	}
	end()
	deadline := time.Now().Add(2 * time.Second)
	for !fired.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !fired.Load() {
		t.Fatal("never fired after the wait")
	}
	if got := time.Duration(at.Load()); got < 380*time.Millisecond {
		t.Fatalf("fired at %v, before 300ms waited + 100ms active", got)
	}
}

func TestAfterActiveStopAndPlain(t *testing.T) {
	var n atomic.Int32
	stop := AfterActive(30*time.Millisecond, nil, func() { n.Add(1) })
	time.Sleep(80 * time.Millisecond)
	if n.Load() != 1 || stop() {
		t.Fatal("plain timer", n.Load())
	}
	var tr Tracker
	stop = AfterActive(30*time.Millisecond, func() (bool, time.Duration) { return tr.State("t") }, func() { n.Add(1) })
	if !stop() {
		t.Fatal("stop before due")
	}
	time.Sleep(80 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatal("fired after stop")
	}
}
