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

func stopChatAndWait(s *ChatStore) {
	s.mu.Lock()
	done := s.runDone
	s.mu.Unlock()
	s.Stop()
	if done != nil {
		<-done
	}
}

func withFastChatBackoff(t *testing.T) {
	t.Helper()
	origRetry, origMax, origFast, origSettle := chatRetryBase, chatRetryMax, chatFastBase, chatSettleWindow
	chatRetryBase = 60 * time.Millisecond
	chatRetryMax = 240 * time.Millisecond
	chatFastBase = 30 * time.Millisecond
	chatSettleWindow = 200 * time.Millisecond
	t.Cleanup(func() {
		chatRetryBase = origRetry
		chatRetryMax = origMax
		chatFastBase = origFast
		chatSettleWindow = origSettle
	})
}

// TestChatStoreBacksOffOnKeptMissWithMustReplace ensures that when a loaded
// pane gets a replacement request (session_changed or SyncSession) and
// GET /api/herdr/chat returns an error/miss that keeps existing items on screen
// (pane_not_found, read_failed, HTTP 500 without page), run() backs off instead
// of spinning follow() -> followReplace -> loadLatest() at full CPU.
func TestChatStoreBacksOffOnKeptMissWithMustReplace(t *testing.T) {
	withFastChatBackoff(t)

	for _, tc := range []struct {
		name    string
		trigger string
		status  int
		body    string
	}{
		{"session_changed_pane_not_found", "ws", http.StatusOK, `{"error":{"code":"pane_not_found","message":"no chat transcript for this pane"}}`},
		{"sync_session_read_failed", "sync", http.StatusOK, `{"error":{"code":"read_failed","message":"boom"}}`},
		{"sync_session_no_agent_session_grace", "sync", http.StatusOK, `{"error":{"code":"no_agent_session","message":"none yet"}}`},
		{"sync_session_http_500", "sync", http.StatusInternalServerError, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			mode := "s1"
			gets := 0
			wsCount := 0
			sendCh := make(chan string, 1)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ws/herdr/chat" {
					c, err := websocket.Accept(w, r, nil)
					if err != nil {
						return
					}
					defer c.CloseNow()
					mu.Lock()
					wsCount++
					n := wsCount
					mu.Unlock()
					_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"tick","end":50}`))
					if n == 1 {
						select {
						case msg := <-sendCh:
							_ = c.Write(r.Context(), websocket.MessageText, []byte(msg))
						case <-r.Context().Done():
						}
						return
					}
					<-r.Context().Done()
					return
				}
				mu.Lock()
				gets++
				cur := mode
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch cur {
				case "s1":
					fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":50,"items":[{"id":"m1","kind":"user","text":"one"}]}}`)
				case "err":
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.body)
				case "s2":
					fmt.Fprint(w, `{"session_id":"s2","page":{"start":0,"end":30,"items":[{"id":"s2-1","kind":"user","text":"recovered"}]}}`)
				}
			}))
			defer srv.Close()

			s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
			s.Start()
			defer stopChatAndWait(s)

			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				mu.Lock()
				ready := wsCount >= 1
				mu.Unlock()
				if ready && len(s.State().Items) == 1 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			// Queue a stale nudge before the miss to verify it does not defeat backoff.
			s.Nudge()

			mu.Lock()
			mode = "err"
			baseGets, baseWS := gets, wsCount
			mu.Unlock()

			if tc.trigger == "ws" {
				sendCh <- `{"type":"session_changed"}`
			} else {
				s.SyncSession("s2")
			}

			time.Sleep(360 * time.Millisecond)
			mu.Lock()
			deltaGets, deltaWS := gets-baseGets, wsCount-baseWS
			mu.Unlock()
			if deltaGets < 1 || deltaGets > 5 {
				t.Fatalf("expected 1..5 GETs during 360ms outage (backoff), got %d", deltaGets)
			}
			if deltaWS != 0 {
				t.Fatalf("expected 0 WS dials while mustReplace and load failed, got %d", deltaWS)
			}
			if st := s.State(); st.Phase.Kind != "ready" || len(st.Items) != 1 || st.Items[0].ID != "m1" {
				t.Fatalf("expected kept items during outage, got %+v", st)
			}

			mu.Lock()
			mode = "s2"
			mu.Unlock()
			s.Nudge()
			deadline = time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				st := s.State()
				if len(st.Items) == 1 && st.Items[0].ID == "s2-1" {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatalf("store did not recover after outage; state=%+v", s.State())
		})
	}
}

// TestChatStoreBacksOffOnRepeatedImmediateFollowReloads ensures that a stream
// repeatedly forcing followCatchUp (tick ahead of GET end) or followReplace
// (session_changed) backs off after the first immediate reload, and that Nudge
// spam while failing cannot defeat backoff.
func TestChatStoreBacksOffOnRepeatedImmediateFollowReloads(t *testing.T) {
	withFastChatBackoff(t)

	for _, msg := range []string{`{"type":"tick","end":150}`, `{"type":"session_changed"}`} {
		t.Run(msg, func(t *testing.T) {
			var mu sync.Mutex
			gets := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ws/herdr/chat" {
					c, err := websocket.Accept(w, r, nil)
					if err != nil {
						return
					}
					defer c.CloseNow()
					_ = c.Write(r.Context(), websocket.MessageText, []byte(msg))
					<-r.Context().Done()
					return
				}
				mu.Lock()
				gets++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":50,"items":[{"id":"m1","kind":"user","text":"one"}]}}`)
			}))
			defer srv.Close()

			s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
			s.Start()
			time.Sleep(320 * time.Millisecond)
			stopChatAndWait(s)

			mu.Lock()
			total := gets
			mu.Unlock()
			if total < 2 || total > 6 {
				t.Fatalf("expected 2..6 GETs in 320ms with backoff for %s, got %d", msg, total)
			}
		})
	}

	// Nudge spam while failing with mustReplace stays bounded by chatFastBase.
	var mu sync.Mutex
	mode := "s1"
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/herdr/chat" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			<-r.Context().Done()
			return
		}
		mu.Lock()
		gets++
		cur := mode
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if cur == "s1" {
			fmt.Fprint(w, `{"session_id":"s1","page":{"start":0,"end":50,"items":[{"id":"m1","kind":"user","text":"one"}]}}`)
			return
		}
		fmt.Fprint(w, `{"error":{"code":"pane_not_found"}}`)
	}))
	defer srv.Close()

	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	s.Start()
	defer stopChatAndWait(s)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(s.State().Items) == 0 {
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	mode = "err"
	baseGets := gets
	mu.Unlock()
	s.SyncSession("s2")
	for i := 0; i < 30; i++ {
		s.Nudge()
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	delta := gets - baseGets
	mu.Unlock()
	if delta > 12 {
		t.Fatalf("expected nudge spam to be bounded by chatFastBase (<=12 GETs in 300ms), got %d", delta)
	}
}
