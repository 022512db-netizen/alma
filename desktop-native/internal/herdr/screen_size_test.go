package herdr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The screen socket carries the view's grid to the host: the size asked
// for before the socket opened, each change once it settles (a drag's
// sizes as one), nothing for the same size, and the same size again when
// the view claims it back.
func TestScreenFeedSendsTheViewsSize(t *testing.T) {
	old := ScreenSizeSettle
	ScreenSizeSettle = 30 * time.Millisecond
	defer func() { ScreenSizeSettle = old }()

	var mu sync.Mutex
	var got [][2]int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/herdr/screen" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"read":{"text":"$ "}}}`))
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"screen","seq":1,"read":{"text":"$ "},"cols":200,"rows":120}`))
		for {
			_, b, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var m struct {
				Type       string
				Cols, Rows int
			}
			if json.Unmarshal(b, &m) == nil && m.Type == "size" {
				mu.Lock()
				got = append(got, [2]int{m.Cols, m.Rows})
				mu.Unlock()
			}
		}
	}))
	defer srv.Close()

	f := NewScreenFeed(&Backend{Base: srv.URL, HTTP: srv.Client()}, "hc:t1", nil, nil)
	defer f.Close()
	f.SetSize(111, 42)
	wait := func(want ...[2]int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			g := append([][2]int(nil), got...)
			mu.Unlock()
			if len(g) == len(want) {
				for i := range want {
					if g[i] != want[i] {
						t.Fatalf("sent %v, want %v", g, want)
					}
				}
				return
			}
			if len(g) > len(want) || time.Now().After(deadline) {
				t.Fatalf("sent %v, want %v", g, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait([2]int{111, 42})
	// A drag: only where it stopped goes.
	f.SetSize(112, 42)
	f.SetSize(113, 43)
	f.SetSize(120, 44)
	time.Sleep(100 * time.Millisecond)
	wait([2]int{111, 42}, [2]int{120, 44})
	f.SetSize(120, 44)
	f.SetSize(0, 0) // not laid out: no size
	time.Sleep(100 * time.Millisecond)
	wait([2]int{111, 42}, [2]int{120, 44})
	f.ClaimSize()
	time.Sleep(100 * time.Millisecond)
	wait([2]int{111, 42}, [2]int{120, 44}, [2]int{120, 44})
}
