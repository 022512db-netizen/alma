package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Regenerate Title posts to the thread's regenerate-title, and a refusal
// comes back as a toast with the server's reason.
func TestUx23RegenTitle(t *testing.T) {
	var hits atomic.Int32
	var path atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		path.Store(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte(`{"error":"No title came back"}`))
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	a.state("t1").data.Messages = []api.Message{{ID: "m1"}}
	a.ux23RegenTitle("t1")
	deadline := time.Now().Add(5 * time.Second)
	for len(a.toasts) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := path.Load(); got != "POST /api/threads/t1/regenerate-title" {
		t.Fatalf("request %v", got)
	}
	if len(a.toasts) == 0 || !strings.Contains(a.toasts[0].title, "No title came back") {
		t.Fatalf("toasts %+v", a.toasts)
	}

	// A thread known to have no messages asks nothing of the server.
	a.state("t1").data.Messages = []api.Message{}
	n := hits.Load()
	a.ux23RegenTitle("t1")
	if hits.Load() != n || len(a.toasts) != 2 {
		t.Fatal("an empty thread was sent to be named")
	}
}
