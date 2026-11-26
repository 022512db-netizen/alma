package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestG23PluginsPrime: a waking Node is handed, once and quietly, the
// known updates the idle host kept (the broadcast went out at the check).
func TestG23PluginsPrime(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, r.URL.Path+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	_, ps, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(ps)
	s := &Server{}
	ctx := context.Background()
	s.pluginsPrime(ctx, port) // nothing kept: no call
	s.plugHost.known = []any{"u1"}
	s.pluginsPrime(ctx, port)
	s.pluginsPrime(ctx, port) // once
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || bodies[0] != `/__alma_go/plugins {"op":"set-updates","updates":["u1"],"quiet":true}` {
		t.Fatalf("bridge bodies %q", bodies)
	}
	if s.plugHost.known != nil {
		t.Fatal("the list stays after the prime")
	}
}
