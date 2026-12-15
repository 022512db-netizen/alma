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

// A personal run ends at Claude Code's reply, not when the agent's
// background tasks drain (Discord: Kotori0629).
func TestTurnGuardEndsAtReply(t *testing.T) {
	old := ReplyEndGrace
	ReplyEndGrace = 20 * time.Millisecond
	defer func() { ReplyEndGrace = old }()
	reply := map[string]any{"sessionUpdate": "usage_update", "used": 100.0, "cost": map[string]any{"amount": 0.01, "currency": "USD"}}
	followUp := map[string]any{"sessionUpdate": "usage_update", "used": 100.0, "cost": map[string]any{"amount": 0.01},
		"_meta": map[string]any{"_claude/origin": map[string]any{"kind": "task-notification"}}}
	midTurn := map[string]any{"sessionUpdate": "usage_update", "used": 50.0}
	if !IsReplyUsageUpdate(reply) || IsReplyUsageUpdate(followUp) || IsReplyUsageUpdate(midTurn) {
		t.Fatal("reply detection")
	}

	run := func(end bool, note func(g *TurnGuard)) (any, bool) {
		g := NewTurnGuard(TurnHooks{EndAtReply: func() bool { return end }}, -1)
		agent := make(chan struct{})
		defer close(agent)
		got := make(chan any, 1)
		go func() {
			res, _ := g.Prompt(context.Background(), "s1", func(string) {}, func() (any, error) {
				<-agent
				return "agent", nil
			})
			got <- res
		}()
		for !g.HasInflight() {
			time.Sleep(time.Millisecond)
		}
		note(g)
		select {
		case r := <-got:
			return r, true
		case <-time.After(300 * time.Millisecond):
			return nil, false
		}
	}

	res, ended := run(true, func(g *TurnGuard) { g.NoteReply("s1") })
	if !ended {
		t.Fatal("a personal run kept waiting for the agent after its reply")
	}
	if o, ok := res.(interface{ GetString(string) string }); !ok || o.GetString("stopReason") != "end_turn" {
		t.Fatalf("early end = %#v, want end_turn", res)
	}
	if _, ended := run(true, func(g *TurnGuard) {}); ended {
		t.Fatal("ended with no reply")
	}
	if _, ended := run(true, func(g *TurnGuard) { g.NoteReply("other") }); ended {
		t.Fatal("another session's reply ended the turn")
	}
	if _, ended := run(false, func(g *TurnGuard) { g.NoteReply("s1") }); ended {
		t.Fatal("a chat turn ended before the agent")
	}
}

// A turn that ends by itself at its reply keeps the agent's response.
func TestTurnGuardReplyKeepsAgentResponse(t *testing.T) {
	old := ReplyEndGrace
	ReplyEndGrace = time.Second
	defer func() { ReplyEndGrace = old }()
	g := NewTurnGuard(TurnHooks{EndAtReply: func() bool { return true }}, -1)
	agent := make(chan struct{})
	got := make(chan any, 1)
	go func() {
		res, _ := g.Prompt(context.Background(), "s1", func(string) {}, func() (any, error) {
			<-agent
			return "agent", nil
		})
		got <- res
	}()
	for !g.HasInflight() {
		time.Sleep(time.Millisecond)
	}
	g.NoteReply("s1")
	close(agent)
	if r := <-got; r != "agent" {
		t.Fatalf("got %#v, want the agent's response", r)
	}
}

func TestGuardSoftCancel(t *testing.T) {
	var hardCancel, ignored atomic.Int32
	g := NewTurnGuard(TurnHooks{
		OnCancel:        func() { hardCancel.Add(1) },
		OnCancelIgnored: func() { ignored.Add(1) },
	}, 30*time.Millisecond)
	if g.SoftCancel() {
		t.Fatal("SoftCancel returned true with nothing in flight")
	}

	// Agent ignores cancel: SoftCancel sends session/cancel once, never fires
	// OnCancel or OnCancelIgnored past grace, and deduplicates repeat calls.
	b := newFakeAgent(false)
	done := make(chan struct{})
	go func() {
		_, _ = g.Prompt(context.Background(), "s-soft", b.cancel, b.prompt)
		close(done)
	}()
	eventually(t, g.HasInflight)
	if !g.SoftCancel() {
		t.Fatal("SoftCancel returned false while prompt was in flight")
	}
	if g.SoftCancel() {
		t.Fatal("second SoftCancel for the same inflight prompt should be false")
	}
	time.Sleep(80 * time.Millisecond)
	if hardCancel.Load() != 0 || ignored.Load() != 0 {
		t.Fatalf("SoftCancel fired hardCancel=%d ignored=%d", hardCancel.Load(), ignored.Load())
	}
	b.mu.Lock()
	cancels := append([]string{}, b.cancels...)
	b.mu.Unlock()
	if len(cancels) != 1 || cancels[0] != "s-soft" {
		t.Fatalf("cancels = %v, want [s-soft]", cancels)
	}
	close(b.end)
	<-done
}
