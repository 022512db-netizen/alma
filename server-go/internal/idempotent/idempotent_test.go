package idempotent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func keyed(method, path, key string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(`{"method":"agent.prompt"}`))
	if key != "" {
		r.Header.Set(Header, key)
	}
	return r
}

// A prompt sent, its tunnel dropped before the answer, and sent again on
// the next link: the agent gets it once and both calls get its answer.
func TestRetryReplaysFirstAnswer(t *testing.T) {
	c := New()
	var runs atomic.Int32
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, `{"result":{"ok":true}}`)
	})
	first := httptest.NewRecorder()
	c.Serve(first, keyed("POST", "/api/herdr/rpc", "k1"), next)
	retry := httptest.NewRecorder()
	c.Serve(retry, keyed("POST", "/api/herdr/rpc", "k1"), next)
	if got := runs.Load(); got != 1 {
		t.Fatalf("handler ran %d times, want 1", got)
	}
	if retry.Code != 200 || retry.Body.String() != `{"result":{"ok":true}}` {
		t.Fatalf("replay = %d %q", retry.Code, retry.Body.String())
	}
	if retry.Header().Get(ReplayHeader) != "1" || first.Header().Get(ReplayHeader) != "" {
		t.Fatalf("replay header: first %q retry %q", first.Header().Get(ReplayHeader), retry.Header().Get(ReplayHeader))
	}
	if retry.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("replay lost headers: %v", retry.Header())
	}
	// Another key, or the same key on another route, runs.
	c.Serve(httptest.NewRecorder(), keyed("POST", "/api/herdr/rpc", "k2"), next)
	c.Serve(httptest.NewRecorder(), keyed("POST", "/api/other", "k1"), next)
	if got := runs.Load(); got != 3 {
		t.Fatalf("handler ran %d times, want 3", got)
	}
}

// The retry lands while the first run is still going (the Mac is slow to
// answer and the phone's link was switched): it waits and gets the same
// answer, and the first run is not cancelled by its caller going away.
func TestRetryWaitsForRunningFirst(t *testing.T) {
	c := New()
	release := make(chan struct{})
	started := make(chan struct{})
	var runs atomic.Int32
	var firstCtxErr atomic.Value
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		close(started)
		<-release
		if err := r.Context().Err(); err != nil {
			firstCtxErr.Store(err)
		}
		_, _ = io.WriteString(w, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.Serve(httptest.NewRecorder(), keyed("POST", "/api/herdr/rpc", "k").WithContext(ctx), next)
	}()
	<-started
	cancel() // the tunnel that carried the first call dropped
	retry := httptest.NewRecorder()
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.Serve(retry, keyed("POST", "/api/herdr/rpc", "k"), next)
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("handler ran %d times", runs.Load())
	}
	if firstCtxErr.Load() != nil {
		t.Fatalf("first run saw its caller's cancel: %v", firstCtxErr.Load())
	}
	if retry.Body.String() != "done" {
		t.Fatalf("retry got %q", retry.Body.String())
	}
}

func TestAppliesOnlyToKeyedWrites(t *testing.T) {
	if Applies(keyed("GET", "/api/x", "k")) {
		t.Fatal("GET applies")
	}
	if Applies(keyed("POST", "/api/x", "")) {
		t.Fatal("unkeyed applies")
	}
	if Applies(keyed("POST", "/api/x", strings.Repeat("k", maxKeyLen+1))) {
		t.Fatal("oversized key applies")
	}
	if !Applies(keyed("POST", "/api/x", "k")) {
		t.Fatal("keyed POST does not apply")
	}
}

func TestEntriesExpire(t *testing.T) {
	c := New()
	now := time.Unix(1000, 0)
	c.Now = func() time.Time { return now }
	var runs atomic.Int32
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { runs.Add(1) })
	c.Serve(httptest.NewRecorder(), keyed("POST", "/p", "k"), next)
	now = now.Add(c.TTL + time.Second)
	c.Serve(httptest.NewRecorder(), keyed("POST", "/p", "k"), next)
	if runs.Load() != 2 {
		t.Fatalf("expired key replayed: runs %d", runs.Load())
	}
	c.Max = 2
	for _, k := range []string{"a", "b", "c", "d"} {
		c.Serve(httptest.NewRecorder(), keyed("POST", "/p", k), next)
	}
	c.mu.Lock()
	n := len(c.m)
	c.mu.Unlock()
	if n > 3 { // the cap is enforced on the next sweep
		t.Fatalf("cache holds %d entries over cap 2", n)
	}
}

// A handler that panics still releases the retries waiting on it.
func TestPanicReleasesWaiters(t *testing.T) {
	c := New()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") })
	func() {
		defer func() { _ = recover() }()
		c.Serve(httptest.NewRecorder(), keyed("POST", "/p", "k"), next)
	}()
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		rec := httptest.NewRecorder()
		c.Serve(rec, keyed("POST", "/p", "k"), next)
		done <- rec
	}()
	select {
	case rec := <-done:
		if rec.Code != 500 {
			t.Fatalf("retry after panic = %d", rec.Code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("retry hung after the first run panicked")
	}
}
