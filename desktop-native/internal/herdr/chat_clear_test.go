package herdr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// TestResumeSessionChangeRefetchesFullPage: when a `since=` resume request
// discovers a new `session_id` (e.g. an agy rewind branch flip `~cN`) and the
// server answered with an empty delta, ChatStore must re-fetch without `since=`
// instead of replacing its items with `[]`.
func TestResumeSessionChangeRefetchesFullPage(t *testing.T) {
	var mu sync.Mutex
	session := "agy-1"
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		cur := session
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("since") != "" {
			fmt.Fprintf(w, `{"session_id":%q,"page":{"start":100,"end":100,"items":[]}}`, cur)
			return
		}
		if cur == "agy-1" {
			fmt.Fprintf(w, `{"session_id":%q,"page":{"start":0,"end":100,"items":[{"id":"m1","kind":"user","text":"one"},{"id":"m2","kind":"assistant","text":"two"},{"id":"m3","kind":"user","text":"three"}]}}`, cur)
			return
		}
		fmt.Fprintf(w, `{"session_id":%q,"page":{"start":0,"end":60,"items":[{"id":"m1","kind":"user","text":"one"},{"id":"m2","kind":"assistant","text":"two"}]}}`, cur)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	if got := s.State().Items; len(got) != 3 {
		t.Fatalf("initial load: %+v", got)
	}

	mu.Lock()
	session = "agy-1~c2"
	mu.Unlock()
	s.loadLatest(context.Background())
	got := s.State().Items
	if len(got) != 2 || got[0].ID != "m1" || got[1].ID != "m2" {
		t.Fatalf("after session change on resume: got %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 || queries[1] != "limit=60&pane=p1&since=100" || queries[2] != "limit=60&pane=p1" {
		t.Fatalf("queries: %q", queries)
	}
}
