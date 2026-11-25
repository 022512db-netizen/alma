package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG23ActivityOwed: once an idle answer stood in for Node's GET
// /api/activity-recorder/config (which runs ensureActivityServices()),
// a later state read asks Node to ensure the store, as the eager Node
// would already have it.
func TestG23ActivityOwed(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ensureError":null,"store":true,"recorder":null}`)
	}))
	defer srv.Close()
	s := &Server{Bridge: nodebridge.New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "")}
	ctx := context.Background()
	if _, err := s.activityState(ctx, false); err != nil {
		t.Fatal(err)
	}
	s.activityOwed.Store(true)
	if st, err := s.activityState(ctx, false); err != nil || !st.Store {
		t.Fatalf("%+v %v", st, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || !strings.Contains(bodies[0], `"ensure":false`) || !strings.Contains(bodies[1], `"ensure":true`) {
		t.Fatalf("bridge bodies %q", bodies)
	}
}
