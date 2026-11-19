package app

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// gwlFakeEngine answers the engine worker's __gwl calls in place of the
// web view, and records them.
type gwlFakeEngine struct {
	mu    sync.Mutex
	calls []string
	ans   func(js string) gwlRes
}

func (f *gwlFakeEngine) install(t *testing.T) {
	prev := gwlEval
	gwlEval = func(_ *mygo.Page, _ <-chan struct{}, _ time.Duration, js string) gwlRes {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, js)
		return f.ans(js)
	}
	t.Cleanup(func() { gwlEval = prev })
}

func (f *gwlFakeEngine) inits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == "init()" {
			n++
		}
	}
	return n
}

// gwlDrain waits until the worker has run every job queued before it.
func gwlDrain(t *testing.T, a *App) {
	t.Helper()
	done := make(chan struct{})
	a.gwlJob(func(*mygo.Window, *mygo.Page, <-chan struct{}) { close(done) })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the engine worker did not finish its jobs")
	}
}

func gwlTestApp(t *testing.T) (*App, *gwlState) {
	a := New()
	s := a.gwlS()
	loaded := make(chan struct{})
	close(loaded)
	s.loaded = loaded
	t.Cleanup(func() {
		if s.jobs != nil {
			s.jobs <- nil
		}
		gwlMu.Lock()
		delete(gwlStates, a)
		gwlMu.Unlock()
		a.Close()
	})
	return a, s
}

// TestGwlWindowInitsEngine: the Live Coding window starts its engine as
// it opens. With init lazy (on the first play/evaluate, as Electron's
// useLiveCoding made it for chat blocks) the window sat at
// Initializing... for good, as Play is disabled until the engine is
// ready (Discord, 0.4.854).
func TestGwlWindowInitsEngine(t *testing.T) {
	f := &gwlFakeEngine{ans: func(string) gwlRes { return gwlRes{OK: true} }}
	f.install(t)
	a, s := gwlTestApp(t)
	if gwlStatusOf(s) != gwlStatusInitializing || !gwlPlayDisabled(s) {
		t.Fatalf("before the engine: status %d, play disabled %v", gwlStatusOf(s), gwlPlayDisabled(s))
	}
	a.gwlStartWorker(s)
	gwlDrain(t, a)
	if !slices.Equal(f.calls, []string{"init()"}) {
		t.Fatalf("calls %q, want the window to init the engine on its own", f.calls)
	}
	if !s.ready || s.loading || s.err != "" {
		t.Fatalf("ready %v loading %v err %q", s.ready, s.loading, s.err)
	}
	if gwlStatusOf(s) != gwlStatusReady || gwlPlayDisabled(s) {
		t.Fatalf("status %d, play disabled %v; want Ready and Play enabled", gwlStatusOf(s), gwlPlayDisabled(s))
	}
}

// TestGwlInitFailureShows: an engine that fails to init says so, rather
// than spinning on Initializing..., and Play stays enabled to retry.
func TestGwlInitFailureShows(t *testing.T) {
	var mu sync.Mutex
	broken := true
	f := &gwlFakeEngine{ans: func(js string) gwlRes {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case js == "init()" && broken:
			return gwlRes{Error: "Failed to load Strudel"}
		case js == "play()":
			return gwlRes{Error: "no audio device"} // no poll to start
		}
		return gwlRes{OK: true}
	}}
	f.install(t)
	a, s := gwlTestApp(t)
	a.gwlStartWorker(s)
	gwlDrain(t, a)
	if s.ready || s.loading || s.err != "Failed to load Strudel" {
		t.Fatalf("ready %v loading %v err %q", s.ready, s.loading, s.err)
	}
	if gwlStatusOf(s) != gwlStatusFailed {
		t.Fatalf("status %d, want Failed", gwlStatusOf(s))
	}
	if gwlPlayDisabled(s) {
		t.Fatal("Play disabled after a failed init: nothing could retry it")
	}

	mu.Lock()
	broken = false
	mu.Unlock()
	a.gwlToggle()
	gwlDrain(t, a)
	if n := f.inits(); n != 2 {
		t.Fatalf("%d inits, want Play to retry the failed one", n)
	}
	if !s.ready || gwlStatusOf(s) != gwlStatusReady {
		t.Fatalf("after the retry: ready %v status %d", s.ready, gwlStatusOf(s))
	}
}
