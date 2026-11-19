package memories

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

type readyFake struct {
	asks, nodeReadies atomic.Int32
	state             nodebridge.MemoryStatus
	err               error
	epoch             int
}

func newReadiness(fk *readyFake, rb *Rebuild) *Readiness {
	return &Readiness{
		Ask: func(context.Context) (*nodebridge.MemoryStatus, error) {
			fk.asks.Add(1)
			if fk.err != nil {
				return nil, fk.err
			}
			s := fk.state
			return &s, nil
		},
		NodeReady: func(context.Context) (bool, error) { fk.nodeReadies.Add(1); return true, nil },
		Epoch:     func() int { return fk.epoch },
		Rebuild:   rb,
	}
}

func servedRebuild(enabled string) *Rebuild {
	rb := &Rebuild{}
	rb.mu.Lock()
	rb.served = router.New(enabled).Enabled(Group)
	rb.mu.Unlock()
	return rb
}

func TestReadinessLatches(t *testing.T) {
	ctx := context.Background()
	fk := &readyFake{epoch: 1}
	rd := newReadiness(fk, servedRebuild(""))
	// Not initialized yet: asked every time, not ready.
	for range 3 {
		if ok, err := rd.Ready(ctx); ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if fk.asks.Load() != 3 {
		t.Fatal(fk.asks.Load())
	}
	fk.state.Initialized = true
	for range 50 {
		if ok, err := rd.Ready(ctx); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if fk.asks.Load() != 4 || fk.nodeReadies.Load() != 0 {
		t.Fatal(fk.asks.Load(), fk.nodeReadies.Load())
	}
	// A restarted Node is asked again.
	fk.epoch = 2
	fk.state.Initialized = false
	if ok, _ := rd.Ready(ctx); ok {
		t.Fatal("restarted Node not asked")
	}
	if fk.asks.Load() != 5 {
		t.Fatal(fk.asks.Load())
	}
}

func TestReadinessInitError(t *testing.T) {
	ctx := context.Background()
	msg := "sqlite-vec"
	fk := &readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: false, Error: &msg}}
	rd := newReadiness(fk, servedRebuild(""))
	for range 3 {
		if ok, _ := rd.Ready(ctx); ok {
			t.Fatal("ready with an init error")
		}
	}
	if fk.asks.Load() != 3 {
		t.Fatal("an init error must not latch")
	}
	fk.err = errors.New("down")
	if _, err := rd.Ready(ctx); err == nil {
		t.Fatal("error lost")
	}
}

func TestReadinessRebuildState(t *testing.T) {
	ctx := context.Background()
	fk := &readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}
	rb := servedRebuild("")
	pushed := 0
	rb.Progress = func(context.Context, *jsonx.Object) error { pushed++; return nil }
	rd := newReadiness(fk, rb)
	set := func(st string) {
		rb.mu.Lock()
		rb.status = st
		rb.mu.Unlock()
	}
	// Go's state flips before Node hears it: ready follows what Node saw.
	set("rebuilding")
	if ok, _ := rd.Ready(ctx); !ok {
		t.Fatal("not ready before Node heard of the rebuild")
	}
	rb.push(ctx)
	if ok, _ := rd.Ready(ctx); ok {
		t.Fatal("ready while Node sees a rebuild")
	}
	set("completed")
	if ok, _ := rd.Ready(ctx); ok {
		t.Fatal("ready before Node heard the rebuild end")
	}
	rb.push(ctx)
	if ok, _ := rd.Ready(ctx); !ok {
		t.Fatal("not ready after the rebuild")
	}
	// A failed push leaves Node's state as it was.
	set("rebuilding")
	rb.Progress = func(context.Context, *jsonx.Object) error { return errors.New("x") }
	rb.push(ctx)
	if ok, _ := rd.Ready(ctx); !ok {
		t.Fatal("a failed push changed Node's state")
	}
	if fk.asks.Load() != 1 || pushed != 2 {
		t.Fatal(fk.asks.Load(), pushed)
	}
}

func TestReadinessAsksNode(t *testing.T) {
	ctx := context.Background()
	for name, rd := range map[string]*Readiness{
		"no rebuild":    newReadiness(&readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}, nil),
		"group off":     newReadiness(&readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}, servedRebuild("-memories")),
		"routes off":    newReadiness(&readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}, servedRebuild("off")),
		"node rebuilds": newReadiness(&readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}, func() *Rebuild { rb := servedRebuild(""); rb.nodeOwned = true; return rb }()),
	} {
		node := 0
		rd.NodeReady = func(context.Context) (bool, error) { node++; return true, nil }
		for range 3 {
			if ok, err := rd.Ready(ctx); !ok || err != nil {
				t.Fatal(name, ok, err)
			}
		}
		if node != 3 {
			t.Fatalf("%s: Node asked %d times", name, node)
		}
	}
}

func TestReadinessKillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_MEMORY_STATUS", "1")
	ctx := context.Background()
	fk := &readyFake{epoch: 1, state: nodebridge.MemoryStatus{Initialized: true}}
	rd := newReadiness(fk, servedRebuild(""))
	for range 3 {
		if _, err := rd.Ready(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := rd.State(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if fk.nodeReadies.Load() != 3 || fk.asks.Load() != 3 {
		t.Fatal(fk.nodeReadies.Load(), fk.asks.Load())
	}
}
