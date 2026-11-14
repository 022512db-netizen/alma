package acpsession

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAgent: Prompt blocks until end() (or cancel, when it honours it).
type fakeAgent struct {
	mu       sync.Mutex
	cancels  []string
	honour   bool
	end      chan struct{}
	onCancel func()
}

func newFakeAgent(honour bool) *fakeAgent {
	return &fakeAgent{honour: honour, end: make(chan struct{})}
}

func (a *fakeAgent) cancel(sid string) {
	a.mu.Lock()
	a.cancels = append(a.cancels, sid)
	a.mu.Unlock()
	if a.onCancel != nil {
		a.onCancel()
	}
	if a.honour {
		select {
		case <-a.end:
		default:
			close(a.end)
		}
	}
}

func (a *fakeAgent) prompt() (any, error) { <-a.end; return "end_turn", nil }

func (a *fakeAgent) cancelled() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.cancels...)
}

func eventually(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition never held")
}

func TestGuardCancelOnAbort(t *testing.T) {
	var starts, settles atomic.Int32
	g := NewTurnGuard(TurnHooks{OnPromptStart: func() { starts.Add(1) }, OnPromptSettled: func() { settles.Add(1) }}, -1)
	a := newFakeAgent(true)
	ctx, stop := context.WithCancel(context.Background())
	out := make(chan any)
	go func() { r, _ := g.Prompt(ctx, "s1", a.cancel, a.prompt); out <- r }()
	eventually(t, g.HasInflight)
	if starts.Load() != 1 || settles.Load() != 0 {
		t.Fatal("start")
	}
	stop()
	<-out
	if c := a.cancelled(); len(c) != 1 || c[0] != "s1" || settles.Load() != 1 || g.HasInflight() {
		t.Fatal(c)
	}
}

func TestGuardSettlesOnError(t *testing.T) {
	var settles atomic.Int32
	g := NewTurnGuard(TurnHooks{OnPromptSettled: func() { settles.Add(1) }}, -1)
	_, err := g.Prompt(context.Background(), "s1", nil, func() (any, error) { return nil, errors.New("agent died") })
	if err == nil || settles.Load() != 1 {
		t.Fatal(err)
	}
}

func TestGuardCancelIgnored(t *testing.T) {
	ignored := make(chan struct{}, 1)
	g := NewTurnGuard(TurnHooks{OnCancelIgnored: func() { ignored <- struct{}{} }}, 50*time.Millisecond)
	a := newFakeAgent(false)
	ctx, stop := context.WithCancel(context.Background())
	go g.Prompt(ctx, "s1", a.cancel, a.prompt)
	eventually(t, g.HasInflight)
	stop()
	select {
	case <-ignored:
	case <-time.After(2 * time.Second):
		t.Fatal("not reported")
	}
	close(a.end)
}

func TestGuardHonouredCancelNotReported(t *testing.T) {
	var ignored atomic.Int32
	g := NewTurnGuard(TurnHooks{OnCancelIgnored: func() { ignored.Add(1) }}, 30*time.Millisecond)
	a := newFakeAgent(true)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Prompt(ctx, "s1", a.cancel, a.prompt); close(done) }()
	eventually(t, g.HasInflight)
	stop()
	<-done
	time.Sleep(80 * time.Millisecond)
	if ignored.Load() != 0 {
		t.Fatal("honoured cancel reported")
	}
}

func TestGuardAbortAfterEndCancelsNothing(t *testing.T) {
	g := NewTurnGuard(TurnHooks{}, -1)
	a := newFakeAgent(true)
	ctx1, stop1 := context.WithCancel(context.Background())
	close(a.end)
	g.Prompt(ctx1, "s1", a.cancel, a.prompt)
	b := newFakeAgent(true)
	go g.Prompt(context.Background(), "s2", b.cancel, b.prompt)
	eventually(t, g.HasInflight)
	stop1()
	time.Sleep(20 * time.Millisecond)
	if len(a.cancelled())+len(b.cancelled()) != 0 || !g.HasInflight() {
		t.Fatal("a stale abort cancelled the later turn")
	}
	close(b.end)
}

func TestGuardPreAbortedCancels(t *testing.T) {
	g := NewTurnGuard(TurnHooks{}, -1)
	a := newFakeAgent(true)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	g.Prompt(ctx, "s1", a.cancel, a.prompt)
	if c := a.cancelled(); len(c) != 1 {
		t.Fatal(c)
	}
}

func TestGuardOnCancelOrderAndPanics(t *testing.T) {
	var order []string
	var mu sync.Mutex
	push := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	g := NewTurnGuard(TurnHooks{OnCancel: func() { push("onCancel") }}, -1)
	a := newFakeAgent(true)
	a.onCancel = func() { push("cancel") }
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Prompt(ctx, "s1", a.cancel, a.prompt); close(done) }()
	eventually(t, g.HasInflight)
	stop()
	<-done
	mu.Lock()
	if len(order) != 2 || order[0] != "cancel" || order[1] != "onCancel" {
		t.Fatal(order)
	}
	mu.Unlock()

	ignored := make(chan struct{}, 1)
	g = NewTurnGuard(TurnHooks{OnCancel: func() { panic("ps failed") }, OnCancelIgnored: func() { ignored <- struct{}{} }}, 30*time.Millisecond)
	b := newFakeAgent(false)
	ctx, stop = context.WithCancel(context.Background())
	go g.Prompt(ctx, "s1", b.cancel, b.prompt)
	eventually(t, g.HasInflight)
	stop()
	select {
	case <-ignored:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel undone by a panicking hook")
	}
	close(b.end)
}

func TestGuardNothingInFlight(t *testing.T) {
	var n atomic.Int32
	g := NewTurnGuard(TurnHooks{OnCancel: func() { n.Add(1) }}, -1)
	if g.Cancel() || n.Load() != 0 {
		t.Fatal("cancel with nothing in flight")
	}
}
