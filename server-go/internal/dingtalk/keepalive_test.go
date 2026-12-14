package dingtalk

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// keepaliveGateway is a gateway that never sends a frame; answer says
// whether its socket answers pings (it reads) or has gone deaf.
func keepaliveGateway(t *testing.T, answer bool) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/gateway/connections/open":
			io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"endpoint":"ws`+strings.TrimPrefix(srv.URL, "http")+`/gateway","ticket":"t"}`)
		case "/gateway":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			if !answer {
				<-r.Context().Done()
				return
			}
			for {
				if _, _, err := c.Read(r.Context()); err != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func keepaliveRun(t *testing.T, answer bool, d time.Duration) []error {
	srv := keepaliveGateway(t, answer)
	var mu sync.Mutex
	var states []error
	st := &Stream{
		API:       &API{ClientID: "id", ClientSecret: "s", HTTP: srv.Client(), APIBase: srv.URL},
		Keepalive: 50 * time.Millisecond,
		Backoff:   time.Hour,
		OnState: func(err error) {
			mu.Lock()
			states = append(states, err)
			mu.Unlock()
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	st.Run(ctx)
	mu.Lock()
	defer mu.Unlock()
	return append([]error(nil), states...)
}

// An idle but healthy link stays up: nothing comes for many keepalive
// periods, and the pings keep being answered (Discord: Jason, every idle
// link dropped at 90 s).
func TestStreamIdleStaysUp(t *testing.T) {
	states := keepaliveRun(t, true, 600*time.Millisecond)
	if len(states) != 1 || states[0] != nil {
		t.Fatalf("states %v, want one connect and no drop", states)
	}
}

// A link whose pings go unanswered is dropped.
func TestStreamDeafLinkDrops(t *testing.T) {
	states := keepaliveRun(t, false, 600*time.Millisecond)
	if len(states) != 2 || states[0] != nil || states[1] == nil || !strings.Contains(states[1].Error(), "ping") {
		t.Fatalf("states %v, want connect then a ping drop", states)
	}
}
