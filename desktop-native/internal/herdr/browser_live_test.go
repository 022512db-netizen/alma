package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The Remote Browser asks for acknowledged frames and acknowledges each one
// it takes in, so the computer there keeps only a few on their way.
func TestBrowserLiveAcksFrames(t *testing.T) {
	query := make(chan string, 1)
	acks := make(chan float64, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query <- r.URL.RawQuery
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(m map[string]any) {
			b, _ := json.Marshal(m)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		send(map[string]any{"type": "status", "bound": true, "url": "https://a.b/"})
		send(map[string]any{"type": "frame", "data": "/9j/", "width": 800, "height": 600, "seq": 1})
		send(map[string]any{"type": "frame", "data": "/9j/", "width": 800, "height": 600, "seq": 2})
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(data, &m) == nil && m["type"] == "frame_ack" {
				acks <- num(m["seq"])
			}
		}
	}))
	defer srv.Close()

	l := NewBrowserLive(&Backend{Base: srv.URL, HTTP: srv.Client()}, 7, nil)
	defer l.Close()
	if q := <-query; q != "ack=1&audio=1&tab=7" {
		t.Fatalf("query = %q", q)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, want := range []float64{1, 2} {
		select {
		case got := <-acks:
			if got != want {
				t.Fatalf("ack %v, want %v", got, want)
			}
		case <-ctx.Done():
			t.Fatalf("no ack for frame %v", want)
		}
	}
	if st := l.State(); st.Phase != ScreenLivePhase || st.StillSeq != 2 || st.Width != 800 {
		t.Fatalf("state %+v", st)
	}
}
