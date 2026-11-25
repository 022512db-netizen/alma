package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestRefetchOnlyWhatIsOnScreen: thread_updated and a reconnect read the
// open thread again at once; another live thread only when it is drawn or
// opened. Each one read again on every event was 86 reads a minute of a
// 2 MB conversation over a remote computer's relay (Discord: 羡鱼).
func TestRefetchOnlyWhatIsOnScreen(t *testing.T) {
	var mu sync.Mutex
	reads := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(r.URL.Path, "/api/threads/")
		if !ok {
			fmt.Fprint(w, `[{"id":"bg","title":"T"},{"id":"open","title":"T"}]`)
			return
		}
		mu.Lock()
		reads[id]++
		mu.Unlock()
		fmt.Fprintf(w, `{"id":%q,"title":"T","messages":[]}`, id)
	}))
	defer srv.Close()
	posted := make(chan func(), 64)
	a := New()
	a.ctx, a.cancel = context.WithCancel(context.Background())
	defer a.cancel()
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	count := func(id string) int {
		mu.Lock()
		defer mu.Unlock()
		return reads[id]
	}
	// settle runs what the fetches post back until each thread has been
	// read want[id] times, then a little longer to catch any extra read.
	settle := func(want map[string]int) {
		t.Helper()
		drain := func(d time.Duration) {
			end := time.After(d)
			for {
				select {
				case fn := <-posted:
					fn()
				case <-end:
					return
				}
			}
		}
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			drain(20 * time.Millisecond)
			done := true
			for id, n := range want {
				done = done && count(id) == n
			}
			if done {
				break
			}
		}
		drain(50 * time.Millisecond)
		for id, n := range want {
			if got := count(id); got != n {
				t.Fatalf("%s read %d times, want %d", id, got, n)
			}
		}
	}

	a.openThread("bg")
	a.openThread("open")
	settle(map[string]int{"bg": 1, "open": 1})

	a.handleEvent(ev("thread_updated", map[string]any{"id": "bg", "title": "Renamed"}))
	a.handleEvent(ev("thread_updated", map[string]any{"id": "open", "title": "Renamed"}))
	settle(map[string]int{"bg": 1, "open": 2})
	if !a.states["bg"].stale {
		t.Fatal("the thread off screen was not marked to read again")
	}

	a.refreshAll() // a reconnect
	settle(map[string]int{"bg": 1, "open": 3})

	// Drawn (a split or Team pane): read once, however many changes came.
	a.fetchThread("bg") // what chat() does for a stale state
	settle(map[string]int{"bg": 2, "open": 3})
	if a.states["bg"].stale {
		t.Fatal("still marked after the read")
	}
	a.handleEvent(ev("thread_updated", map[string]any{"id": "bg"}))
	a.openThread("bg") // opened: the entry read covers it
	settle(map[string]int{"bg": 3, "open": 3})
	if a.states["bg"].stale {
		t.Fatal("still marked after the entry read")
	}
}
