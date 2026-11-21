package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// pinsHost is a host whose Alma keeps the pins; push sends a socket message.
func pinsHost(t *testing.T, keeps bool) (*Store, func(v any), *[]map[string]any, *bool) {
	t.Helper()
	var mu sync.Mutex
	pins := []any{"a"}
	var puts []map[string]any
	refuse := false
	msgs := make(chan any, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/info", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"online":true}`)) })
	mux.HandleFunc("/api/herdr/pins", func(w http.ResponseWriter, r *http.Request) {
		if !keeps {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPut {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			puts = append(puts, b)
			if refuse {
				http.Error(w, "no", http.StatusInternalServerError)
				return
			}
			if l, ok := b["tabs"].([]any); ok {
				pins = l
			} else if b["pinned"] == true {
				pins = append(pins, b["tab"])
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tabs": pins})
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"snapshot","snapshot":{"workspaces":[],"tabs":[],"panes":[]}}`))
		for {
			select {
			case v := <-msgs:
				b, _ := json.Marshal(v)
				_ = c.Write(r.Context(), websocket.MessageText, b)
			case <-r.Context().Done():
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	s.Start()
	t.Cleanup(s.Stop)
	return s, func(v any) { msgs <- v }, &puts, &refuse
}

func waitPins(t *testing.T, s *Store, want []string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reflect.DeepEqual(s.State().Pins, want) {
			return
		}
	}
	t.Fatalf("pins %q, want %q", s.State().Pins, want)
}

func TestStorePins(t *testing.T) {
	s, push, puts, refuse := pinsHost(t, true)
	waitPins(t, s, []string{"a"})
	ctx := context.Background()
	if err := s.SetPinned(ctx, "b", true); err != nil {
		t.Fatal(err)
	}
	waitPins(t, s, []string{"a", "b"})
	if p := (*puts)[0]; p["tab"] != "b" || p["pinned"] != true {
		t.Fatalf("put %v", p)
	}
	// Another client pinned one: the socket says so.
	push(map[string]any{"type": "pins", "tabs": []any{"a", "b", "c"}})
	waitPins(t, s, []string{"a", "b", "c"})
	if err := s.SetPins(ctx, []string{"c"}); err != nil {
		t.Fatal(err)
	}
	waitPins(t, s, []string{"c"})
	// Refused: the list is read again.
	*refuse = true
	if err := s.SetPinned(ctx, "d", true); err == nil {
		t.Fatal("no error from a refused pin")
	}
	waitPins(t, s, []string{"c"})
}

func TestStorePinsOlderHost(t *testing.T) {
	s, _, _, _ := pinsHost(t, false)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !s.State().Live; time.Sleep(20 * time.Millisecond) {
	}
	time.Sleep(200 * time.Millisecond)
	if st := s.State(); !st.Live || st.Pins != nil {
		t.Fatalf("live %v pins %q", st.Live, st.Pins)
	}
}
