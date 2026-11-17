package app

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The Gallery removes one image, or clears all after its confirmation: the
// grid changes at once, the server is told, and a refused removal says so.
func TestGalleryRemoveAndClear(t *testing.T) {
	var mu sync.Mutex
	var got []string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		f := fail
		mu.Unlock()
		if f {
			http.Error(w, `{"error":"nope"}`, http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	ch := make(chan func(), 4)
	a.post = func(f func()) { ch <- f }
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			l := len(got)
			mu.Unlock()
			if l >= n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("requests: %v", got)
	}

	g := &a.gw().gal
	g.images = []api.GwImage{{ID: "m1-0"}, {ID: "m1-1"}, {ID: "m2-0"}}
	g.total, g.hasMore = 3, false

	a.gwGalleryRemove("m1-1")
	if len(g.images) != 2 || g.images[0].ID != "m1-0" || g.images[1].ID != "m2-0" || g.total != 2 {
		t.Fatalf("after remove: %+v total %d", g.images, g.total)
	}
	wait(1)

	a.gwGalleryClear()
	if len(g.images) != 0 || g.total != 0 || g.hasMore {
		t.Fatalf("after clear: %+v total %d", g.images, g.total)
	}
	wait(2)
	mu.Lock()
	if got[0] != "DELETE /api/gallery/images/m1-1" || got[1] != "DELETE /api/gallery/images" {
		t.Fatalf("requests: %v", got)
	}
	fail = true
	mu.Unlock()

	g.images, g.total = []api.GwImage{{ID: "m3-0"}}, 1
	a.gwGalleryRemove("m3-0")
	select {
	case f := <-ch:
		f()
	case <-time.After(5 * time.Second):
		t.Fatal("the refused removal never came back")
	}
	if len(a.toasts) == 0 || a.toasts[len(a.toasts)-1].kind != toastError {
		t.Fatal("a refused removal shows no error")
	}
}
