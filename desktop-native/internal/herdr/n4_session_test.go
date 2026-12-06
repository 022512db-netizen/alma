package herdr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// TestN4ChatSessionChange mirrors origin 4aafa602's chatStore tests: a page
// from another session replaces the chat; an unavailable pane drops it; a
// read error keeps it.
func TestN4ChatSessionChange(t *testing.T) {
	var mu sync.Mutex
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	reply := func(s string) { mu.Lock(); body = s; mu.Unlock() }
	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	ctx := context.Background()
	ids := func() (out []string) {
		for _, it := range s.State().Items {
			out = append(out, it.ID)
		}
		return out
	}

	reply(`{"session_id":"s1","settings":{"model":"opus"},"page":{"start":0,"end":100,"items":[{"id":"a","kind":"user","text":"one"},{"id":"b","kind":"assistant","text":"two"}]}}`)
	s.loadLatest(ctx)
	gen := s.State().Generation
	if got := ids(); len(got) != 2 {
		t.Fatalf("first: %v", got)
	}

	// Another session, no stream said so: the page replaces the chat.
	reply(`{"session_id":"s2","page":{"start":0,"end":40,"items":[{"id":"x","kind":"user","text":"new"}]}}`)
	s.loadLatest(ctx)
	if got := ids(); len(got) != 1 || got[0] != "x" || s.State().Generation == gen || s.end != 40 {
		t.Fatalf("session change: %v gen %d end %d", got, s.State().Generation, s.end)
	}

	// The same session merges.
	reply(`{"session_id":"s2","page":{"start":40,"end":60,"items":[{"id":"y","kind":"assistant","text":"more"}]}}`)
	s.loadLatest(ctx)
	if got := ids(); len(got) != 2 || got[1] != "y" {
		t.Fatalf("same session: %v", got)
	}

	// A read error is the same session: everything stays, and the chat
	// keeps following (chatKeepsThrough).
	reply(`{"error":{"code":"read_failed"}}`)
	s.loadLatest(ctx)
	if st := s.State(); len(st.Items) != 2 || st.Phase.Kind != "ready" {
		t.Fatalf("read_failed: %+v", st)
	}

	// No transcript any more, past the grace: the old session's messages go.
	gen = s.State().Generation
	reply(`{"error":{"code":"no_transcript"}}`)
	s.loadLatest(ctx)
	if got := ids(); len(got) != 2 {
		t.Fatalf("a moment's miss: %v", got)
	}
	s.mu.Lock()
	s.missSince = time.Now().Add(-chatMissGrace)
	s.mu.Unlock()
	s.loadLatest(ctx)
	if st := s.State(); len(st.Items) != 0 || len(st.Queued) != 0 || st.Settings != nil || st.Phase.Kind != "unavailable" || st.Generation == gen || s.sessionID != "" || !s.mustReplace {
		t.Fatalf("unavailable: %+v", st)
	}
}
