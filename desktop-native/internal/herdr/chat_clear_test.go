package herdr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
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

// TestResumeShrinkRefetchesFullPage: when a transcript is replaced by a shorter
// file under the same session_id, a `since=` resume returns page.End < s.end;
// ChatStore must refetch without `since=` and replace stale items.
func TestResumeShrinkRefetchesFullPage(t *testing.T) {
	var mu sync.Mutex
	shrank := false
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		isShrank := shrank
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !isShrank {
			fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":200,"items":[{"id":"m1","kind":"user","text":"old1"},{"id":"m2","kind":"assistant","text":"old2"}]}}`)
			return
		}
		if r.URL.Query().Get("since") != "" {
			fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":40,"items":[{"id":"n1","kind":"user","text":"new1"}]}}`)
			return
		}
		fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":40,"items":[{"id":"n1","kind":"user","text":"new1"}]}}`)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.loadLatest(context.Background())
	if got := s.State().Items; len(got) != 2 {
		t.Fatalf("initial load: %+v", got)
	}
	mu.Lock()
	shrank = true
	mu.Unlock()
	s.loadLatest(context.Background())
	got := s.State().Items
	if len(got) != 1 || got[0].ID != "n1" {
		t.Fatalf("after shrink: got %+v, want [n1]", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 || queries[2] != "limit=60&pane=p1" {
		t.Fatalf("expected full refetch after shrink, got queries %q", queries)
	}
}

// TestChatStoreWatchdogTickDriftAndSyncSession verifies that follow() recovers
// from a silent WS (watchdog), catches up on tick end drift, and restarts
// immediately when SyncSession reports a new session_id.
func TestChatStoreWatchdogTickDriftAndSyncSession(t *testing.T) {
	origTick, origUntick := chatTickSilence, chatUntickSilence
	chatTickSilence = 120 * time.Millisecond
	chatUntickSilence = 120 * time.Millisecond
	defer func() {
		chatTickSilence = origTick
		chatUntickSilence = origUntick
	}()

	var mu sync.Mutex
	session := "s1"
	wsNum := 0
	var itemsJSON = `[{"id":"m1","kind":"user","text":"one"}]`
	endOff := 50

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/herdr/chat" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			mu.Lock()
			wsNum++
			n := wsNum
			mu.Unlock()
			switch n {
			case 1:
				// Go completely silent until client watchdog drops us; meanwhile new item lands.
				mu.Lock()
				itemsJSON = `[{"id":"m1","kind":"user","text":"one"},{"id":"m2","kind":"assistant","text":"after-watchdog"}]`
				endOff = 100
				mu.Unlock()
				<-r.Context().Done()
			case 2:
				// Send a tick whose end is ahead of client's end (150 > 100) to force catch-up.
				mu.Lock()
				itemsJSON = `[{"id":"m1","kind":"user","text":"one"},{"id":"m2","kind":"assistant","text":"after-watchdog"},{"id":"m3","kind":"assistant","text":"after-tick-drift"}]`
				endOff = 150
				mu.Unlock()
				_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"tick","end":150}`))
				<-r.Context().Done()
			default:
				// Keep alive with ticks until SyncSession closes it.
				_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"tick","end":150}`))
				<-r.Context().Done()
			}
			return
		}
		mu.Lock()
		curSess, curItems, curEnd := session, itemsJSON, endOff
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"session_id":%q,"page":{"start":0,"end":%d,"items":%s}}`, curSess, curEnd, curItems)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.Start()
	defer s.Stop()

	waitUntil := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s; state=%+v", msg, s.State())
	}

	waitUntil(func() bool {
		st := s.State()
		return len(st.Items) == 3 && st.Items[2].ID == "m3"
	}, "watchdog + tick drift recovery")

	// Now switch session via snapshot SyncSession: active WS must abort immediately and load s2.
	mu.Lock()
	session = "s2"
	itemsJSON = `[{"id":"s2-1","kind":"user","text":"switched"}]`
	endOff = 40
	mu.Unlock()
	s.SyncSession("s2")

	waitUntil(func() bool {
		st := s.State()
		return len(st.Items) == 1 && st.Items[0].ID == "s2-1"
	}, "SyncSession immediate reload")
}
