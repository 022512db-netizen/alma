package app

import (
	"testing"
	"time"
)

// TestBpgDestroyQueuesNoNil: destroy stops the worker without a nil func on
// its queue (the worker called it: a crash, X: Ethon21088), and calls that
// race it, or come after it, neither panic nor queue a nil.
func TestBpgDestroyQueuesNoNil(t *testing.T) {
	w := &bpgWidget{q: make(chan func(), 64), stop: make(chan struct{})}
	w.destroy()
	w.destroy()
	for range 100 {
		w.do(func() {})
		w.kick()
		w.draining.Store(false)
	}
	time.Sleep(50 * time.Millisecond)
	for len(w.q) > 0 {
		if fn := <-w.q; fn == nil {
			t.Fatal("a nil func was queued")
		}
	}
	select {
	case <-w.stop:
	default:
		t.Fatal("stop is still open after destroy")
	}
}
