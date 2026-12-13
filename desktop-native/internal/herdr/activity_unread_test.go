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

// Discord (Cerk): after an update every herdr conversation came back
// unread. One this computer never followed, whose last reply is older than
// the moment it was first sighted, is read; one it follows that finished
// unseen, or a new one that replies later, is news.
func TestUpdateKeepsConversationsRead(t *testing.T) {
	s := NewStore(&Backend{HostID: "h"})
	a := NewActivity(s, nil)
	a.mu.Lock()
	a.st = ActivityState{Times: map[string]int64{"old": 1000}, Seen: map[string]int64{"old": 500}, Baseline: 100}
	a.mu.Unlock()
	panes := []Pane{
		{ID: "old", Agent: "claude", AgentStatus: StatusDone},
		{ID: "back", Agent: "codex", AgentStatus: StatusDone},
		{ID: "new", Agent: "claude", AgentStatus: StatusDone},
	}
	s.update(func(x *State) {
		x.Live = true
		x.Seq++
		x.Snapshot = Snapshot{Panes: panes}
	})
	now := nowMs()
	time.Sleep(3 * time.Millisecond)
	a.transcriptTime("old", 1000)
	a.transcriptTime("back", now-60_000) // replied before the update
	a.transcriptTime("new", now+5_000)   // replied after it was first sighted
	st := a.State()
	if !IsUnread(&st, panes[0]) {
		t.Fatal("a followed conversation that finished unseen is not unread")
	}
	if IsUnread(&st, panes[1]) {
		t.Fatalf("a conversation back under a new id came back unread: %+v", st)
	}
	if !IsUnread(&st, panes[2]) {
		t.Fatal("a new conversation's later reply is not unread")
	}
	// Its next reply is news again.
	time.Sleep(3 * time.Millisecond)
	a.transcriptTime("back", nowMs()+10_000)
	st = a.State()
	if !IsUnread(&st, panes[1]) {
		t.Fatal("a later reply of a read conversation is not unread")
	}
}

func TestMarkAllSeen(t *testing.T) {
	a := &Activity{st: ActivityState{Times: map[string]int64{"p": 500, "q": 600}, Seen: map[string]int64{}, Baseline: 100}}
	p := Pane{ID: "p", Agent: "claude", AgentStatus: StatusDone}
	q := Pane{ID: "q", Agent: "codex", AgentStatus: StatusDone}
	a.MarkAllSeen([]string{"p", "q"})
	st := a.State()
	if IsUnread(&st, p) || IsUnread(&st, q) {
		t.Fatalf("still unread: %+v", st)
	}
}
