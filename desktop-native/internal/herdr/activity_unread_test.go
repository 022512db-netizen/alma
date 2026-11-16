package herdr

import (
	"testing"
	"time"
)

func TestMarkUnread(t *testing.T) {
	a := &Activity{st: ActivityState{Times: map[string]int64{"p": 500, "q": 50}, Seen: map[string]int64{"p": 900, "q": 900}, Baseline: 100}}
	p := Pane{ID: "p", Agent: "claude", AgentStatus: StatusDone}
	q := Pane{ID: "q", Agent: "claude", AgentStatus: StatusDone}
	st := a.State()
	if IsUnread(&st, p) || IsUnread(&st, q) {
		t.Fatal("read panes are unread")
	}
	a.MarkUnread("p")
	a.MarkUnread("q")
	st = a.State()
	if !IsUnread(&st, p) || !IsUnread(&st, q) {
		t.Fatalf("marked unread but read: %+v", st)
	}
	if st.Times["p"] != 500 {
		t.Fatalf("p's time moved to %d", st.Times["p"])
	}
	if st.Times["q"] != 101 {
		t.Fatalf("q before the baseline: time %d, want 101", st.Times["q"])
	}
}

// A run the user stopped settles read; the next one, finished while the
// user is away, is news again.
func TestStoppedSettlesRead(t *testing.T) {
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
	unread := func() bool {
		st := a.State()
		return IsUnread(&st, Pane{ID: "p", Agent: "claude", AgentStatus: StatusDone})
	}
	set(StatusWorking)
	a.Stopped("p")
	set(StatusIdle)
	set(StatusDone)
	if unread() {
		t.Fatal("a run the user stopped came back unread")
	}
	set(StatusWorking)
	set(StatusDone)
	if !unread() {
		t.Fatal("the next run, finished unseen, is not unread")
	}
}
