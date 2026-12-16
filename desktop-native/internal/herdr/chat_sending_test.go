package herdr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// sendingMac answers /api/herdr/chat with whatever body is set.
func sendingMac(t *testing.T) (*ChatStore, func(string)) {
	var mu sync.Mutex
	body := `{"error":{"code":"no_agent_session"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	set := func(b string) {
		mu.Lock()
		body = b
		mu.Unlock()
	}
	return NewChatStore(NewChatBackend("local", srv.URL), "p1"), set
}

func sendingIDs(st ChatState) []string {
	var ids []string
	for _, it := range st.Sending {
		ids = append(ids, it.ID)
	}
	return ids
}

// A new chat: the pane has no transcript until the agent writes one, and
// what was sent shows at once all the same, until the transcript has it.
func TestChatSendingFirstMessageOfANewChat(t *testing.T) {
	s, set := sendingMac(t)
	ctx := context.Background()
	s.loadLatest(ctx)
	if ph := s.State().Phase; ph.Kind != "unavailable" || ph.Code != "no_agent_session" {
		t.Fatalf("phase %+v", ph)
	}
	before := s.State().AppendCount
	id := s.Send("hello\n  there")
	st := s.State()
	if len(st.Sending) != 1 || st.Sending[0].ID != id || st.Sending[0].Kind != KindUser || st.AppendCount != before+1 {
		t.Fatalf("not shown at once: %+v", st)
	}
	s.Sent(id)
	// Still no session: it stays.
	s.loadLatest(ctx)
	if got := sendingIDs(s.State()); len(got) != 1 {
		t.Fatalf("dropped before the transcript had it: %v", got)
	}
	set(`{"page":{"start":0,"end":10,"items":[{"id":"u1","kind":"user","text":"hello there"}]}}`)
	s.loadLatest(ctx)
	st = s.State()
	if st.Phase.Kind != "ready" || len(st.Items) != 1 || len(st.Sending) != 0 {
		t.Fatalf("the transcript's row takes its place: %+v", st)
	}
}

// Live items: the message the transcript has goes; one it reworded (a
// paste, a path) takes the oldest with it; another stays.
func TestChatSendingArrives(t *testing.T) {
	s, set := sendingMac(t)
	ctx := context.Background()
	set(`{"page":{"start":0,"end":10,"items":[{"id":"a","kind":"user","text":"earlier"}]}}`)
	s.loadLatest(ctx)
	one := s.Send("one")
	two := s.Send("two")
	three := s.Send("three")
	s.mu.Lock()
	s.end = 10
	s.mu.Unlock()
	set(`{"page":{"start":10,"end":20,"items":[{"id":"b","kind":"user","text":"two"},{"id":"a","kind":"user","text":"earlier"}]}}`)
	s.loadLatest(ctx)
	if got := sendingIDs(s.State()); len(got) != 2 || got[0] != one || got[1] != three {
		t.Fatalf("after two: %v", got)
	}
	set(`{"page":{"start":20,"end":30,"items":[{"id":"c","kind":"user","text":"<pasted_content>one</pasted_content> reworded"}]}}`)
	s.loadLatest(ctx)
	if got := sendingIDs(s.State()); len(got) != 1 || got[0] != three {
		t.Fatalf("after a reworded one: %v", got)
	}
	// Queued while the agent works: the queue has it.
	set(`{"page":{"start":30,"end":30,"items":[]},"queued":[{"id":"q1","text":"<pasted_content>three</pasted_content>"}]}`)
	s.loadLatest(ctx)
	if got := s.State().Sending; len(got) != 0 {
		t.Fatalf("queued: %+v", got)
	}
	_ = two
}

// The Mac didn't take it: it goes at once. The Mac took it but nothing
// ever shows it: it goes after a while.
func TestChatSendingUnsendAndLinger(t *testing.T) {
	old := ChatSentLinger
	ChatSentLinger = 30 * time.Millisecond
	t.Cleanup(func() { ChatSentLinger = old })
	s, _ := sendingMac(t)
	a := s.Send("a")
	b := s.Send("b")
	s.Unsend(a)
	if got := sendingIDs(s.State()); len(got) != 1 || got[0] != b {
		t.Fatalf("unsend: %v", got)
	}
	s.Sent(b)
	deadline := time.Now().Add(2 * time.Second)
	for len(s.State().Sending) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.State().Sending; len(got) != 0 {
		t.Fatalf("still shown: %+v", got)
	}
}

func TestChatStoreWorkingUnavailableRetriesPromptly(t *testing.T) {
	oldIdle, oldWorking := chatUnavailableIdleWait, chatUnavailableWorkingWait
	chatUnavailableIdleWait = 5 * time.Second
	chatUnavailableWorkingWait = 40 * time.Millisecond
	t.Cleanup(func() {
		chatUnavailableIdleWait = oldIdle
		chatUnavailableWorkingWait = oldWorking
	})
	s, set := sendingMac(t)
	s.SetWorking(true)
	s.Start()
	t.Cleanup(s.Stop)

	deadline := time.Now().Add(time.Second)
	for s.State().Phase.Kind != "unavailable" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if ph := s.State().Phase; ph.Kind != "unavailable" || ph.Code != "no_agent_session" {
		t.Fatalf("initial phase %+v", ph)
	}
	// Transcript arrives without any nudge: working pane must recover well before idle wait.
	set(`{"session_id":"s1","page":{"start":0,"end":10,"items":[{"id":"u1","kind":"user","text":"hello"}]}}`)
	deadline = time.Now().Add(time.Second)
	for s.State().Phase.Kind != "ready" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if st := s.State(); st.Phase.Kind != "ready" || len(st.Items) != 1 {
		t.Fatalf("did not recover promptly while working: %+v", st)
	}
}

// States handed out keep what they had.
func TestChatSendingStatesAreSnapshots(t *testing.T) {
	s, _ := sendingMac(t)
	s.Send("a")
	held := s.State()
	s.Send("b")
	if len(held.Sending) != 1 || held.Sending[0].Text != "a" {
		t.Fatalf("held: %+v", held.Sending)
	}
}
