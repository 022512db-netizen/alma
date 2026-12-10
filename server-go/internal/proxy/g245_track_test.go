package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestG245Track: Track hears of each forwarded request and its done runs
// once the answer is over (the backend has answered).
func TestG245Track(t *testing.T) {
	var open atomic.Int64
	var seen atomic.Int64
	b, _ := newPair(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(open.Load())
		io.WriteString(w, "ok")
	}))
	addr := strings.TrimPrefix(b.URL, "http://")
	p := New(func() string { return addr }, nil)
	done := make(chan struct{}, 1)
	p.Track = func(r *http.Request) func() {
		open.Add(1)
		return func() { open.Add(-1); done <- struct{}{} }
	}
	fs := httptest.NewServer(p)
	t.Cleanup(fs.Close)
	f := fs.URL
	resp, err := http.Get(f + "/x")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if seen.Load() != 1 {
		t.Fatalf("open while the backend answered: %d", seen.Load())
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("done never ran")
	}
	if open.Load() != 0 {
		t.Fatalf("open after the answer: %d", open.Load())
	}
	// A nil done is fine.
	p.Track = func(*http.Request) func() { return nil }
	resp, err = http.Get(f + "/y")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
