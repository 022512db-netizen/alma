package heartbeat

import (
	"testing"
	"time"
)

// G22: SelfStart's timer, Node idle. Its tick wakes Node (an op), waits for
// Node's op start, then sends the tick until Node's status shows it taken;
// Node skipping the first ones (its socket not open yet) is retried.
func TestSelfStartTickWakesNodeAndRetries(t *testing.T) {
	ww, we := wakeWindow, wakeEvery
	wakeWindow, wakeEvery = 5*time.Second, 10*time.Millisecond
	t.Cleanup(func() { wakeWindow, wakeEvery = ww, we })
	s, fs, nl := newService(t, `{"heartbeat":{"enabled":true,"intervalMinutes":0.001}}`) // 60 ms
	s.SelfStart()
	if s.Started() {
		t.Fatal("SelfStart is not Node's start")
	}
	deadline := time.Now().Add(3 * time.Second)
	for nl.count("status") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no tick reached Node")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond) // more ticks of the timer: one wake at a time
	if n, k := nl.count("status"), nl.count("tick"); n != 1 || k != 0 {
		t.Fatalf("before Node's start: %d status ops, %d ticks (want the one wake, no tick)", n, k)
	}
	// Node starts; it restarts the interval (an hour now, so only the waiting
	// tick is sent) and skips ticks until its 3rd.
	fs.mu.Lock()
	fs.st = parse(t, `{"heartbeat":{"enabled":true,"intervalMinutes":60}}`)
	fs.mu.Unlock()
	s.Start()
	for time.Now().Before(deadline) && nl.count("tick") < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	nl.mu.Lock()
	nl.last = float64(1)
	nl.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	k := nl.count("tick")
	time.Sleep(100 * time.Millisecond)
	if k < 3 || nl.count("tick") != k {
		t.Fatalf("ticks: %d then %d (want retries until taken, then none)", k, nl.count("tick"))
	}
}

func TestSelfStartNoopOnceStarted(t *testing.T) {
	s, _, nl := newService(t, `{"heartbeat":{"enabled":true,"intervalMinutes":0.001}}`)
	s.Start()
	s.SelfStart()
	time.Sleep(200 * time.Millisecond)
	if nl.count("status") != 0 || nl.count("tick") == 0 {
		t.Fatalf("%d status ops, %d ticks", nl.count("status"), nl.count("tick"))
	}
}

func TestSelfStartDisabledNoTimer(t *testing.T) {
	s, _, nl := newService(t, `{"heartbeat":{"enabled":false,"intervalMinutes":0.001}}`)
	s.SelfStart()
	time.Sleep(150 * time.Millisecond)
	if n := nl.count("status") + nl.count("tick"); n != 0 {
		t.Fatalf("%d ops", n)
	}
}
