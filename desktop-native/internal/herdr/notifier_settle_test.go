package herdr

import (
	"net/http"
	"sync"
	"testing"
	"time"
)

// A pane that reads as done for a moment between two tool calls and goes
// back to working is no finished turn: no toast, so no chime mid-turn
// (Discord: edc). One that stays done is told.
func TestNotifierDoneMustSettle(t *testing.T) {
	old := doneSettle
	doneSettle = 150 * time.Millisecond
	defer func() { doneSettle = old }()

	var mu sync.Mutex
	var got []Alert
	n := &Notifier{reg: NewRegistry("http://127.0.0.1:1", nil, nil), watched: map[string]func(){}, stores: map[string]*Store{}, last: -1}
	n.alert = func(a Alert) { mu.Lock(); got = append(got, a); mu.Unlock() }
	store := NewStore(&Backend{HostID: LocalHostID, Base: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: 200 * time.Millisecond}})
	set := func(st AgentStatus) {
		store.update(func(s *State) {
			s.Connected, s.Live = true, true
			s.Snapshot = Snapshot{Panes: []Pane{{ID: "p1", WorkspaceID: "w1", TabID: "t1", Agent: "claude", AgentStatus: st}}}
			s.Seq++
		})
	}
	stop := n.watch(LocalHostID, store)
	defer stop()
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(got) }

	set(StatusWorking)
	set(StatusDone) // between two tool calls…
	time.Sleep(40 * time.Millisecond)
	set(StatusWorking) // …and back at work
	time.Sleep(1500 * time.Millisecond)
	if c := count(); c != 0 {
		t.Fatalf("a done that flapped back to working was told: %d alerts", c)
	}

	set(StatusDone)
	deadline := time.Now().Add(4 * time.Second)
	for count() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if c := count(); c != 1 {
		t.Fatalf("a done that stayed was told %d times, want 1", c)
	}
}

func TestStillStatus(t *testing.T) {
	s := Snapshot{Panes: []Pane{{ID: "a", AgentStatus: StatusDone}}}
	if !stillStatus(s, "a", StatusDone) || stillStatus(s, "a", StatusWorking) || stillStatus(s, "b", StatusDone) {
		t.Fatal("stillStatus")
	}
}
