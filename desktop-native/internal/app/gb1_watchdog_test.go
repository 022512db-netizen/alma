package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestGb1WatchDelayBacksOff(t *testing.T) {
	want := []time.Duration{4, 8, 16, 30, 30, 30}
	for i, w := range want {
		if got := gb1WatchDelay(i + 1); got != w*time.Second {
			t.Errorf("delay %d = %v, want %v", i+1, got, w*time.Second)
		}
	}
}

// watchApp is an App whose updates land on a channel, pointed at srv, with
// the watchdog's clock shrunk.
func watchApp(t *testing.T, srv *httptest.Server) (*App, chan func()) {
	t.Helper()
	oe, om, og := gb1WatchEvery, gb1WatchMax, gb1WatchGiveUp
	gb1WatchEvery, gb1WatchMax, gb1WatchGiveUp = 20*time.Millisecond, 40*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { gb1WatchEvery, gb1WatchMax, gb1WatchGiveUp = oe, om, og })
	posted := make(chan func(), 256)
	a := &App{states: map[string]*threadState{}, ctx: context.Background(), connected: true}
	a.client = api.NewClient(srv.URL)
	a.post = func(fn func()) { posted <- fn }
	return a, posted
}

func drain(posted chan func(), d time.Duration, until func() bool) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		select {
		case fn := <-posted:
			fn()
			if until != nil && until() {
				return
			}
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// A thread the server is slow to send: the watchdog waits for the fetch in
// flight rather than stacking another every tick, says it is still loading,
// gives up with Retry after its patience — and the late answer still lands.
func TestGb1WatchWaitsForSlowFetch(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"id":"T","title":"t","messages":[]}`))
	}))
	defer srv.Close()
	defer close(release)
	a, posted := watchApp(t, srv)
	a.current = "T"
	a.openThread("T")
	a.gb1Watch("T")
	ts := a.states["T"]

	drain(posted, 150*time.Millisecond, nil)
	if !ts.slow {
		t.Fatal("no 'still loading' after the watchdog fired")
	}
	drain(posted, 500*time.Millisecond, func() bool { return ts.gaveUp })
	if !ts.gaveUp {
		t.Fatal("the watchdog never gave up")
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("%d requests for one slow fetch, want 1", n)
	}
	if d := chatLoadDetail(ts); !strings.Contains(d, "in time") {
		t.Fatalf("detail %q", d)
	}

	release <- struct{}{}
	drain(posted, 2*time.Second, func() bool { return ts.data != nil })
	if ts.data == nil || ts.gaveUp || ts.fetching != 0 {
		t.Fatalf("late answer: data=%v gaveUp=%v fetching=%d", ts.data != nil, ts.gaveUp, ts.fetching)
	}
}

// A server that errors: retries back off rather than hammering every 4s,
// stop at the watchdog's patience, and Retry starts over.
func TestGb1WatchBacksOffOnErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(500)
		w.Write([]byte(`{"error":"Failed to get thread: boom"}`))
	}))
	defer srv.Close()
	a, posted := watchApp(t, srv)
	a.current = "T"
	a.openThread("T")
	a.gb1Watch("T")
	ts := a.states["T"]
	drain(posted, 700*time.Millisecond, func() bool { return ts.gaveUp })
	if !ts.gaveUp {
		t.Fatal("the watchdog never gave up")
	}
	// 400ms of patience at 20, 40, 40… ms: about a dozen, not unbounded.
	n := hits.Load()
	if n < 3 || n > 14 {
		t.Fatalf("%d requests", n)
	}
	if !strings.Contains(chatLoadDetail(ts), "boom") {
		t.Fatalf("detail %q", chatLoadDetail(ts))
	}
	drain(posted, 200*time.Millisecond, nil)
	if hits.Load() != n {
		t.Fatal("requests went on after giving up")
	}

	a.retryThreadLoad("T")
	if ts.gaveUp || ts.err != "" {
		t.Fatal("Retry did not reset the pane")
	}
	drain(posted, 100*time.Millisecond, nil)
	if hits.Load() <= n {
		t.Fatal("Retry fetched nothing")
	}
}
