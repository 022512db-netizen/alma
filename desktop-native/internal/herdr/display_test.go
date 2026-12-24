package herdr

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Kayphoon: a server says it has no desktop, whether or not it runs herdr;
// an Alma that doesn't say is taken to have one.
func TestStoreLearnsNoDisplay(t *testing.T) {
	for _, c := range []struct {
		name, info, health string
		none               bool
	}{
		{"a server", "", `{"status":"ok","display":false}`, true},
		{"a server with herdr", `{"online":true}`, `{"status":"ok","display":false}`, true},
		{"a computer", `{"online":true}`, `{"status":"ok"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			mux := http.NewServeMux()
			if c.info != "" {
				mux.HandleFunc("/api/herdr/info", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.info)) })
			}
			mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
				if c, err := websocket.Accept(w, r, nil); err == nil {
					<-r.Context().Done()
					c.CloseNow()
				}
			})
			mux.HandleFunc("/api/health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.health)) })
			srv := httptest.NewServer(http.StripPrefix("/api/herdr-remote/t/box", mux))
			defer srv.Close()
			s := NewStore(BackendFor("box", srv.URL, "t"))
			s.Start()
			defer s.Stop()
			for end := time.Now().Add(10 * time.Second); !s.State().DisplayAsked; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("never asked")
				}
			}
			if got := s.State().NoDisplay; got != c.none {
				t.Fatalf("NoDisplay = %v, want %v", got, c.none)
			}
		})
	}
}
