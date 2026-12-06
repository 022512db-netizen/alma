package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A chat made by a project's + and left untouched goes when it is left;
// one with a word typed or sent in it stays (X: @LeptonBit).
func TestSbFreshChatGoesWhenLeftUntouched(t *testing.T) {
	var mu sync.Mutex
	n := 0
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/threads":
			n++
			fmt.Fprintf(w, `{"id":"T%d","title":"New Chat","workspaceId":"p1","createdAt":"2026-12-07T00:00:00Z","updatedAt":"2026-12-07T00:00:00Z"}`, n)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/threads/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/api/threads/"))
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := New()
	posted := make(chan func(), 64)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	drain := func(want func() bool) {
		t.Helper()
		end := time.Now().Add(3 * time.Second)
		for !want() && time.Now().Before(end) {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	gone := func(id string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range deleted {
			if d == id {
				return true
			}
		}
		return false
	}
	newIn := func(id string) {
		t.Helper()
		a.sbNewThreadIn("p1")
		drain(func() bool { return a.current == id })
		if a.current != id || a.threadByID(id) == nil {
			t.Fatalf("+ did not open %s (current %q)", id, a.current)
		}
	}

	// Left without a word: it goes, from the list and the server.
	newIn("T1")
	a.navigate("")
	if a.threadByID("T1") != nil {
		t.Fatalf("the untouched chat stayed in the list")
	}
	drain(func() bool { return gone("T1") })
	if !gone("T1") {
		t.Fatalf("the untouched chat was not deleted on the server")
	}

	// Text typed in it keeps it.
	newIn("T2")
	a.draft["T2"] = "half a thought"
	a.navigate("")
	if a.threadByID("T2") == nil {
		t.Fatalf("a chat with unsent text went")
	}

	// A message in it keeps it, then and later.
	newIn("T3")
	ts := a.state("T3")
	next := *ts.data
	next.Messages = []api.Message{{ID: "m1", ThreadID: "T3", Message: api.UIMessage{ID: "m1", Role: "user", Parts: []api.Part{{Type: "text", Text: "hi"}}}}}
	ts.data = &next
	a.navigate("")
	if a.threadByID("T3") == nil || a.sb.fresh["T3"] {
		t.Fatalf("a chat with a message went, or is still taken for untouched")
	}

	// A renamed one stays too.
	newIn("T4")
	a.threadByID("T4").Title = "Plans"
	a.navigate("")
	if a.threadByID("T4") == nil {
		t.Fatalf("a renamed chat went")
	}

	// + from an untouched + chat replaces it.
	newIn("T5")
	newIn("T6")
	if a.threadByID("T5") != nil {
		t.Fatalf("the untouched chat stayed when another + opened")
	}
	if a.threadByID("T6") == nil || a.current != "T6" {
		t.Fatalf("the new chat is not open")
	}
	drain(func() bool { return gone("T5") })
	for _, id := range []string{"T2", "T3", "T4", "T6"} {
		if gone(id) {
			t.Fatalf("%s was deleted", id)
		}
	}
}
