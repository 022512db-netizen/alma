package herdr

import (
	"context"
	"testing"
	"time"
)

// The herdr chat emptied out at random: a read of the pane that came back
// "pane_not_found" (herdr's snapshot lost the pane for a poll) or with no
// session for a moment wiped every message and put up "This pane's agent
// doesn't share a transcript".
func TestChatKeepsMessagesThroughAMomentsMiss(t *testing.T) {
	s, set := sendingMac(t)
	ctx := context.Background()
	page := `{"session_id":"s1","page":{"start":0,"end":10,"items":[{"id":"u1","kind":"user","text":"hello"},{"id":"a1","kind":"assistant","text":"hi"}]}}`
	set(page)
	s.loadLatest(ctx)
	if st := s.State(); st.Phase.Kind != "ready" || len(st.Items) != 2 {
		t.Fatalf("loaded: %+v", st)
	}
	for _, code := range []string{"pane_not_found", "read_failed", "no_agent_session", "transcript_not_found"} {
		set(`{"error":{"code":"` + code + `"}}`)
		s.loadLatest(ctx)
		if st := s.State(); st.Phase.Kind != "ready" || len(st.Items) != 2 {
			t.Fatalf("%s emptied the chat: %+v", code, st)
		}
		set(page)
		s.loadLatest(ctx)
	}

	// An agent that quit for real: its chat clears once the miss outlasts the grace.
	set(`{"error":{"code":"no_agent_session"}}`)
	s.loadLatest(ctx)
	s.mu.Lock()
	s.missSince = time.Now().Add(-chatMissGrace - time.Second)
	s.mu.Unlock()
	s.loadLatest(ctx)
	if st := s.State(); st.Phase.Kind != "unavailable" || len(st.Items) != 0 {
		t.Fatalf("a lasting miss kept the chat: %+v", st)
	}

	// A pane that can't be found never empties it.
	set(page)
	s.loadLatest(ctx)
	set(`{"error":{"code":"pane_not_found"}}`)
	s.mu.Lock()
	s.missSince = time.Now().Add(-time.Hour)
	s.mu.Unlock()
	s.loadLatest(ctx)
	if st := s.State(); len(st.Items) != 2 {
		t.Fatalf("pane_not_found emptied the chat: %+v", st)
	}
}
