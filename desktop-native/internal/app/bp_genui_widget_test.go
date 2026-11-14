package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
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

// Two turns whose widgets share a call id (DeepSeek numbers calls per
// response) keep a widget each, and so do two calls in one message.
func TestBpgPartKeyPerMessage(t *testing.T) {
	msg := func(id string, ids ...string) *api.Message {
		m := &api.Message{ID: id}
		for _, c := range ids {
			m.Message.Parts = append(m.Message.Parts, api.Part{Type: "tool-widgetRenderer", ToolCallID: c})
		}
		return m
	}
	a, b := msg("a", "call_0"), msg("b", "call_0")
	if ka, kb := bpgPartKey(a, &a.Message.Parts[0]), bpgPartKey(b, &b.Message.Parts[0]); ka == kb {
		t.Fatalf("two messages share widget key %q", ka)
	}
	c := msg("c", "call_0", "call_0")
	if k0, k1 := bpgPartKey(c, &c.Message.Parts[0]), bpgPartKey(c, &c.Message.Parts[1]); k0 == k1 {
		t.Fatalf("two parts of one message share widget key %q", k0)
	}
	if k, again := bpgPartKey(a, &a.Message.Parts[0]), bpgPartKey(a, &a.Message.Parts[0]); k != again {
		t.Fatalf("key not stable: %q vs %q", k, again)
	}
}
