package herdr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// TestN2ChatResumesFromOffset: the first load asks for the latest page; a
// reload while holding the chat asks for everything after `end` (since=),
// and what comes back joins what is on screen.
func TestN2ChatResumesFromOffset(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if since := r.URL.Query().Get("since"); since != "" {
			fmt.Fprintf(w, `{"page":{"start":%s,"end":300,"items":[{"id":"b","kind":"assistant","text":"two"},{"id":"c","kind":"user","text":"three"}]}}`, since)
			return
		}
		fmt.Fprint(w, `{"page":{"start":0,"end":100,"items":[{"id":"a","kind":"user","text":"one"}]}}`)
	}))
	defer srv.Close()
	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	if got := s.State().Items; len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("first load: %+v", got)
	}
	s.loadLatest(context.Background())
	got := s.State().Items
	if len(got) != 3 || got[1].ID != "b" || got[2].ID != "c" {
		t.Fatalf("resume: %+v", got)
	}
	if s.end != 300 {
		t.Fatalf("end %d", s.end)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 2 || queries[0] != "limit=60&pane=p1" || queries[1] != "limit=60&pane=p1&since=100" {
		t.Fatalf("queries %q", queries)
	}
	// Another session (mustReplace) starts over from the latest page.
	s.mu.Lock()
	s.mustReplace = true
	s.mu.Unlock()
	if p := s.n2LatestPath(); p != "/api/herdr/chat?limit=60&pane=p1" {
		t.Fatal(p)
	}
}

// ux57: an older Mac answers a resume with the latest page; past the end
// the store holds, it replaces the chat rather than leave a hole.
func TestUx57LatestPastEndReplaces(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		n++
		if n == 1 {
			fmt.Fprint(w, `{"page":{"start":0,"end":100,"items":[{"id":"a","kind":"user","text":"one"}]}}`)
			return
		}
		fmt.Fprint(w, `{"page":{"start":400,"end":500,"items":[{"id":"z","kind":"assistant","text":"late"}]}}`)
	}))
	defer srv.Close()
	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	s.loadLatest(context.Background())
	if got := s.State().Items; len(got) != 1 || got[0].ID != "z" {
		t.Fatalf("items %+v", got)
	}
}
