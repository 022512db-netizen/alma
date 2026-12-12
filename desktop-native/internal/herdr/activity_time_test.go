package herdr

import (
	"testing"
	"time"
)

// Discord (Cerk): a conversation's time is its last reply. Opening it
// (herdr flips done to idle) or a host coming back after an update
// (unknown, then done) must not move it; a run starting or ending does.
func TestActivityTimeIsTheLastRun(t *testing.T) {
	s := NewStore(&Backend{HostID: "h"})
	a := NewActivity(s, nil)
	set := func(st AgentStatus) {
		time.Sleep(3 * time.Millisecond)
		s.update(func(x *State) {
			x.Live = true
			x.Seq++
			x.Snapshot = Snapshot{Panes: []Pane{{ID: "p", Agent: "claude", AgentStatus: st}}}
		})
	}
	tm := func() int64 { return a.State().Times["p"] }
	set(StatusUnknown)
	set(StatusDone)
	if tm() != 0 {
		t.Fatalf("unknown → done set a time: %d", tm())
	}
	set(StatusWorking)
	started := tm()
	if started == 0 {
		t.Fatal("a run starting set no time")
	}
	set(StatusDone)
	ended := tm()
	if ended <= started {
		t.Fatalf("a run ending kept %d, started %d", ended, started)
	}
	set(StatusIdle)
	set(StatusDone)
	if tm() != ended {
		t.Fatalf("opening it moved the time from %d to %d", ended, tm())
	}
}
