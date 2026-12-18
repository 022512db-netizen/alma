package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A provider changed on the remote computer reaches its chat's model list
// without restarting Alma (Discord: jym).
func TestRcProviderChangeReloadsRemoteModels(t *testing.T) {
	var gen atomic.Int32
	changed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models":
			id := "p:old"
			if gen.Load() > 0 {
				id = "p:new"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": id, "name": id}}})
		case "/ws/providers":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			<-changed
			gen.Store(1)
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"provider_updated","data":{}}`))
			_, _, _ = c.Read(r.Context())
		case "/ws/settings":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			_, _, _ = c.Read(r.Context())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := api.NewClient(srv.URL)
	client.Remote = true
	a := &App{ctx: ctx, client: client}
	var ui sync.Mutex // the UI thread: one update at a time
	a.post = func(fn func()) { ui.Lock(); defer ui.Unlock(); fn() }
	a.loadModels(client)
	ui.Lock()
	if len(a.models) != 1 || a.models[0].ID != "p:old" {
		t.Fatalf("first load: %+v", a.models)
	}
	ui.Unlock()
	rcSyncSocketsStart(a, client)
	close(changed)
	deadline := time.Now().Add(5 * time.Second)
	for {
		done := make(chan bool, 1)
		a.update(func() { done <- len(a.models) == 1 && a.models[0].ID == "p:new" })
		if <-done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the remote chat kept the models it read on connect")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRcProviderEvent(t *testing.T) {
	for _, ty := range []string{"provider_created", "provider_updated", "provider_deleted"} {
		if !rcProviderEvent(ty) {
			t.Fatal(ty)
		}
	}
	if rcProviderEvent("thread_updated") {
		t.Fatal("thread_updated")
	}
}
